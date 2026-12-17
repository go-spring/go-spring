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
	"net/http"

	"github.com/gin-gonic/gin"
	StarterGin "go-spring.org/starter-gin"
)

// appDriver is the one Driver both instances are built through: the standard
// assembly from the bundled DefaultDriver, then the application's routes and
// middleware — the same on every server, because the instance name is opaque
// to a driver.
type appDriver struct{}

func (appDriver) CreateServer(ctx context.Context, name string, c StarterGin.Config) (*StarterGin.Server, error) {
	s, err := StarterGin.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	e := s.Engine()
	e.Use(func(ctx *gin.Context) {
		ctx.Header("X-App", "go-spring")
		ctx.Next()
	})
	e.GET("/echo/:name", func(ctx *gin.Context) {
		ctx.JSON(http.StatusOK, gin.H{"message": "Hello, " + ctx.Param("name")})
	})
	e.GET("/greet", func(ctx *gin.Context) {
		ctx.JSON(http.StatusOK, gin.H{"message": "Hi, " + ctx.Query("name")})
	})
	return s, nil
}
