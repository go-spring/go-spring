/*
 * Copyright 2025 The Go-Spring Authors.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *      https://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/seata/seata-go/pkg/rm"
	"github.com/seata/seata-go/pkg/rm/tcc"
	"github.com/seata/seata-go/pkg/tm"
	"go-spring.org/cloud/smoke"
	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
	_ "go-spring.org/starter-transaction-seata-gorm"
	"gorm.io/gorm"
)

// Account is the business row the AT paths write.
type Account struct {
	ID      int64  `gorm:"primaryKey"`
	Name    string `gorm:"column:name;size:64;uniqueIndex"`
	Balance int64  `gorm:"column:balance"`
}

func (Account) TableName() string { return "account" }

// couponTCC is a TCC resource the TC drives: a coupon reserved on Prepare and
// either spent on Commit or released on Rollback. Each phase records that it
// ran so the example can assert the TC really called back.
type couponTCC struct {
	mu     sync.Mutex
	held   map[string]bool // coupon -> reserved
	phases []string
}

func newCouponTCC() *couponTCC { return &couponTCC{held: map[string]bool{}} }

func (c *couponTCC) Prepare(ctx context.Context, params interface{}) (bool, error) {
	code := params.(string)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.held[code] {
		return false, fmt.Errorf("coupon %s already reserved", code)
	}
	c.held[code] = true
	c.phases = append(c.phases, "prepare:"+code)
	return true, nil
}

func (c *couponTCC) Commit(ctx context.Context, bac *tm.BusinessActionContext) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.phases = append(c.phases, "commit")
	return true, nil
}

func (c *couponTCC) Rollback(ctx context.Context, bac *tm.BusinessActionContext) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for code := range c.held {
		delete(c.held, code)
	}
	c.phases = append(c.phases, "rollback")
	return true, nil
}

func (c *couponTCC) GetActionName() string { return "CouponService" }

func (c *couponTCC) recorded() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.phases...)
}

// Service wires the AT datasource and the TCC resource into one place.
type Service struct {
	DB *gormcore.DB `autowire:"seata.order"`
	// Coupon is set at wiring (main), not autowired: the bean is exported as
	// rm.TwoPhaseInterface for the TC registration, which is not this type.
	Coupon *couponTCC
}

func main() {
	coupon := newCouponTCC()
	// The TCC resource is exported as rm.TwoPhaseInterface so the starter's
	// Runner registers it with the TC.
	gs.Provide(coupon).As[rm.TwoPhaseInterface]()
	gs.Provide(&Service{Coupon: coupon}).As[gs.Rooter]()

	smoke.Run(runTest, "Follow the README commands in another terminal.")
}

// globalTx brackets fn in one global transaction on the TC, as business code
// would: the context fn receives carries the XID every branch reads.
func globalTx(ctx context.Context, name string, fn func(ctx context.Context) error) error {
	return tm.WithGlobalTx(ctx, &tm.GtxConfig{Name: name, Timeout: time.Minute}, fn)
}

// runTest drives the AT and TCC paths against the real TC and MySQL, asserts
// the outcomes Seata guarantees and prints a marker per path; returning shuts
// the application down. Any deviation exits non-zero so check.sh fails.
func runTest(ctx context.Context, ts *struct {
	Svc *Service `autowire:""`
}) {
	s := ts.Svc

	// Path 1 — AT commit: a row inserted under a global transaction stays, the
	// branch's undo log is cleaned up by the TC-driven branch commit.
	err := globalTx(ctx, "at-commit", func(ctx context.Context) error {
		return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return tx.Create(&Account{Name: "alice", Balance: 100}).Error
		})
	})
	if err != nil {
		smoke.Fail("at commit path: global transaction: %v", err)
	}
	s.expectRow(ctx, "alice", 100)
	s.expectUndoLog(ctx, 0)
	fmt.Println("at commit path OK: alice=100 undo=0")

	// Path 2 — AT rollback: the insert succeeds locally and its branch is
	// registered, then the business fails, the global transaction rolls back,
	// and the TC-driven branch rollback replays the undo log: the row is gone.
	err = globalTx(ctx, "at-rollback", func(ctx context.Context) error {
		return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Create(&Account{Name: "bob", Balance: 200}).Error; err != nil {
				return err
			}
			return errors.New("business failed after the insert")
		})
	})
	if err == nil {
		smoke.Fail("at rollback path: global transaction should have failed")
	}
	s.expectRow(ctx, "bob", 0)
	s.expectUndoLog(ctx, 0)
	fmt.Println("at rollback path OK: bob absent undo=0")

	// Path 3 — TCC confirm: the branch prepares inside a global transaction
	// that commits, so the TC calls Commit on the resource.
	proxy, err := tcc.NewTCCServiceProxy(s.Coupon)
	if err != nil {
		smoke.Fail("tcc proxy: %v", err)
	}
	err = globalTx(ctx, "tcc-confirm", func(ctx context.Context) error {
		if _, err := proxy.Prepare(ctx, "WELCOME10"); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		smoke.Fail("tcc confirm path: global transaction: %v", err)
	}
	s.Coupon.expectPhases("prepare:WELCOME10", "commit")
	fmt.Println("tcc confirm path OK: prepare,commit called by TC")

	// Path 4 — TCC cancel: the branch prepares, the business then fails, the
	// global transaction rolls back, and the TC calls Rollback on the resource.
	err = globalTx(ctx, "tcc-cancel", func(ctx context.Context) error {
		if _, err := proxy.Prepare(ctx, "NEWUSER"); err != nil {
			return err
		}
		return errors.New("business failed after the prepare")
	})
	if err == nil {
		smoke.Fail("tcc cancel path: global transaction should have failed")
	}
	s.Coupon.expectPhases("prepare:WELCOME10", "commit", "prepare:NEWUSER", "rollback")
	if s.Coupon.heldCount() != 0 {
		smoke.Fail("tcc cancel path: reservation: coupon still reserved after rollback")
	}
	fmt.Println("tcc cancel path OK: prepare,rollback called by TC")

	fmt.Println("== SEATA SMOKE OK ==")
}

// expectRow polls until the account row carries the wanted balance — or is
// absent when want is 0 (the TC-driven branch commit/rollback reaches the RM
// asynchronously).
func (s *Service) expectRow(ctx context.Context, name string, want int64) {
	smoke.Retry(func() error {
		var acc Account
		err := s.DB.WithContext(ctx).Where("name = ?", name).First(&acc).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			if want == 0 {
				return nil
			}
			return fmt.Errorf("account %s missing, want balance %d", name, want)
		}
		if err != nil {
			return err
		}
		if want == 0 {
			return fmt.Errorf("account %s still present with balance %d, want undone", name, acc.Balance)
		}
		if acc.Balance != want {
			return fmt.Errorf("account %s balance=%d, want %d", name, acc.Balance, want)
		}
		return nil
	}, 10*time.Second, fmt.Sprintf("account %s balance %d", name, want))
}

// expectUndoLog polls until the undo_log table holds exactly n rows.
func (s *Service) expectUndoLog(ctx context.Context, n int64) {
	var got int64
	smoke.Retry(func() error {
		if err := s.DB.WithContext(ctx).Raw("SELECT COUNT(*) FROM undo_log").Scan(&got).Error; err != nil {
			return err
		}
		if got != n {
			return fmt.Errorf("undo_log rows=%d, want %d", got, n)
		}
		return nil
	}, 10*time.Second, fmt.Sprintf("undo_log rows %d", n))
}

// expectPhases compares the resource's recorded phases, polling because the
// TC's branch callback arrives asynchronously.
func (c *couponTCC) expectPhases(want ...string) {
	smoke.Retry(func() error {
		got := c.recorded()
		if len(got) != len(want) {
			return fmt.Errorf("phases=%v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				return fmt.Errorf("phases=%v, want %v", got, want)
			}
		}
		return nil
	}, 10*time.Second, fmt.Sprintf("phases %v", want))
}

func (c *couponTCC) heldCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.held)
}
