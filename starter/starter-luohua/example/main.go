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

// Command example runs a minimal go-spring service blank-importing
// starter-luohua: luohua provides the company SSO validator, error catalog and
// log baseline, and the app wires routes on top exactly as with any starter.
package main

import (
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"go-spring.org/cloud/security"
	"go-spring.org/spring/gs"
	StarterGin "go-spring.org/starter-gin"
	StarterLuohua "go-spring.org/starter-luohua"
	"go-spring.org/stdlib/i18n"
)

// Controller holds the luohua defaults the container wired (security.TokenValidator
// from luohua.identity, its concrete *LuohuaSSO to mint tokens, and the luohua
// error catalog). Any bean may be replaced by the app — luohua never forces one.
type Controller struct {
	Validator security.TokenValidator  `autowire:""`
	SSO       *StarterLuohua.LuohuaSSO `autowire:""`
	Messages  i18n.MessageSource       `autowire:""`
}

func (c *Controller) Router() StarterGin.RouterRegister {
	return func(e *gin.Engine) {
		// Open endpoint: mint a luohua token for the demo.
		e.GET("/token", func(ctx *gin.Context) {
			tok, err := c.SSO.Issue("demo-user", "acme", []string{StarterLuohua.AuthorityOrdersRead}, time.Hour)
			if err != nil {
				ctx.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
				return
			}
			ctx.JSON(http.StatusOK, gin.H{"token": tok})
		})

		// Protected group: luohua's validator behind the example's own gin
		// security adapter (security_gin.go).
		auth := e.Group("/api", ginAuthenticate(c.Validator, true),
			ginAuthorize(StarterLuohua.AuthorityOrdersRead))
		auth.GET("/orders", func(ctx *gin.Context) {
			id, _ := security.FromContext(ctx.Request.Context())
			subject := ""
			if id != nil {
				subject = id.Principal.Subject
			}
			msg, _ := c.Messages.Message(ctx.Request.Context(), "luohua.orders.denied")
			ctx.JSON(http.StatusOK, gin.H{"subject": subject, "note": msg})
		})
	}
}

func init() {
	gs.Provide(&Controller{})
	// starter-gin is a plain library: the app exports the gs.Server itself,
	// gated on the address, and passes the controller's router to NewServer.
	gs.Provide(NewServer, gs.IndexArg(0, gs.TagArg("${spring.gin.server}"))).
		Export(gs.As[gs.Server]()).Condition(gs.OnProperty("spring.gin.server.addr"))
}

// NewServer builds the gin server from ${spring.gin.server} and mounts routes.
func NewServer(cfg StarterGin.Config, c *Controller) (*StarterGin.Server, error) {
	return StarterGin.NewServer(cfg, c.Router())
}

func main() {
	// Unset env vars that leak from the developer shell so runs are reproducible
	// and consistent with sibling examples.
	_ = os.Unsetenv("_")
	_ = os.Unsetenv("TERM")
	_ = os.Unsetenv("TERM_SESSION_ID")
	gs.Web(true).Configure(func(app gs.App) {
		app.Property("spring.gin.server.addr", "127.0.0.1:18080")
		app.Property("spring.luohua.identity.secret", "example-secret")
		app.Property("spring.luohua.identity.issuer", "luohua")
		app.Property("spring.luohua.i18n.default-locale", "zh")
	}).Run()
}
