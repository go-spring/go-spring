// Package user provides a GORM-backed implementation of the user repository,
// with the redigo client used as a read-through cache for FindByID.
// Delete this package (and its starter imports) if you don't need a database.
package user

import (
	"context"

	"GS_PROJECT_MODULE/internal/domain/user"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"go-spring.org/cloud/redis"
	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
	"go-spring.org/stdlib/errutil"
	"gorm.io/gorm"
)

// cacheTTL is how long a user stays in the Redis cache.
const cacheTTL = 10 * time.Minute

func init() {
	gs.Provide(&Repo{}).Init((*Repo).migrate)
}

// userPO is the persistence object mapped to the "users" table.
// It is kept separate from the domain entity so storage concerns
// never leak into the domain model.
type userPO struct {
	ID    int64  `gorm:"primaryKey;autoIncrement"`
	Name  string `gorm:"size:128"`
	Email string `gorm:"size:255"`
}

// TableName sets the mapped table name for userPO.
func (userPO) TableName() string { return "users" }

func (po *userPO) toDomain() *user.User {
	return &user.User{ID: po.ID, Name: po.Name, Email: po.Email}
}

func fromDomain(u *user.User) *userPO {
	return &userPO{ID: u.ID, Name: u.Name, Email: u.Email}
}

// Repo is a GORM-backed implementation of the user repository,
// with a Redis read-through cache in front of FindByID.
type Repo struct {
	DB    *gormcore.DB  `autowire:""`
	Redis *redis.Client `autowire:""`
}

// migrate ensures the underlying table exists. It runs after dependency injection.
func (r *Repo) migrate() error {
	return r.DB.AutoMigrate(&userPO{})
}

// cacheKey builds the Redis key for a user ID.
func cacheKey(userID int64) string {
	return "user:" + strconv.FormatInt(userID, 10)
}

// FindByID retrieves a user by ID, using Redis as a read-through cache.
func (r *Repo) FindByID(ctx context.Context, userID int64) (*user.User, error) {
	key := cacheKey(userID)

	// 1. Try cache.
	if data, err := r.Redis.Get(ctx, key).Result(); err == nil {
		var po userPO
		if json.Unmarshal([]byte(data), &po) == nil {
			return po.toDomain(), nil
		}
	}

	// 2. Fall back to the database.
	var po userPO
	if err := r.DB.WithContext(ctx).First(&po, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errutil.Explain(nil, "user %d not found", userID)
		}
		return nil, errutil.Stack(err, "find user %d", userID)
	}

	// 3. Populate cache (best-effort).
	if data, err := json.Marshal(po); err == nil {
		_, _ = r.Redis.Set(ctx, key, data).Ex(int64(cacheTTL / time.Second)).Result()
	}
	return po.toDomain(), nil
}

// Save stores a user, assigns an auto-increment ID, and invalidates the cache.
func (r *Repo) Save(ctx context.Context, u *user.User) error {
	po := fromDomain(u)
	if err := r.DB.WithContext(ctx).Create(po).Error; err != nil {
		return errutil.Stack(err, "save user")
	}
	u.ID = po.ID
	// Invalidate any stale cache entry (best-effort).
	_, _ = r.Redis.Del(ctx, cacheKey(u.ID)).Result()
	return nil
}
