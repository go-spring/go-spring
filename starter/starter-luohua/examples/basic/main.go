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
// The app self-asserts its routes over HTTP and exits non-zero on failure.
package main

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go-spring.org/cloud/security"
	"go-spring.org/cloud/smoke"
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

func (c *Controller) Router() func(e *gin.Engine) {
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
	// starter-gin builds the server from ${spring.gin.api} through the Server
	// bean named after the entry (driver.go), which mounts the controller's routes.
	gs.Provide(func(c *Controller) StarterGin.Server { return &apiServer{c} }).Name("api")
}

func main() {
	smoke.Run(runTest, "The server listens on :18080; follow the README commands in another terminal.")
}

// runTest walks the example's routes over HTTP: /token mints a luohua token,
// the protected route rejects a call without one and accepts the minted token.
//
// It is given the address spring.gin.api listens on.
func runTest(ctx context.Context, ts *struct {
	Addr string `value:"${spring.gin.api.addr}"`
}) {
	base := "http://" + ts.Addr

	var issued struct {
		Token string `json:"token"`
	}
	smoke.Get(base + "/token").AssertStatus(http.StatusOK).JSON(&issued)
	if issued.Token == "" {
		smoke.Fail("/token issued no token")
	}
	fmt.Println("/token issued a luohua token")

	// No token: luohua's validator, behind the example's gin adapter, lets
	// nothing through.
	smoke.Get(base + "/api/orders").AssertStatus(http.StatusUnauthorized)
	fmt.Println("/api/orders without a token: 401")

	// The minted token carries orders:read, and the handler reads its subject
	// back and answers with a message from luohua's catalog.
	req, err := http.NewRequest(http.MethodGet, base+"/api/orders", nil)
	if err != nil {
		smoke.Fail("build GET %s: %v", base+"/api/orders", err)
	}
	req.Header.Set("Authorization", "Bearer "+issued.Token)
	var orders struct {
		Subject string `json:"subject"`
		Note    string `json:"note"`
	}
	smoke.Do(req).AssertStatus(http.StatusOK).JSON(&orders)
	if orders.Subject != "demo-user" {
		smoke.Fail("/api/orders: got subject %q, want %q", orders.Subject, "demo-user")
	}
	if orders.Note != "无权访问订单资源" {
		smoke.Fail("/api/orders: got note %q, want the zh catalog message", orders.Note)
	}
	fmt.Printf("/api/orders with the token: 200, subject=%s note=%s\n", orders.Subject, orders.Note)
}
