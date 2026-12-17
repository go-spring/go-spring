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

// apiDriver is the application's Driver: the standard assembly the bundled
// DefaultDriver builds, then this example's routes and middleware on the live
// engine. It is a bean, so a real application's driver would inject whatever
// its routes need here.
type apiDriver struct{}

func (apiDriver) CreateServer(ctx context.Context, name string, c StarterGin.Config) (*StarterGin.Server, error) {
	s, err := StarterGin.DefaultDriver{}.CreateServer(ctx, name, c)
	if err != nil {
		return nil, err
	}
	e := s.Engine()
	e.POST("/orders", func(c *gin.Context) {
		var req orderRequest
		// ShouldBindJSON decodes the body and then runs the binding
		// tags; one call covers malformed JSON and rule failures.
		if !bind(c, &req, c.ShouldBindJSON(&req)) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"order_id": "ord-" + req.Item, "item": req.Item, "count": req.Count})
	})
	e.GET("/greet", func(c *gin.Context) {
		var req greetRequest
		if !bind(c, &req, c.ShouldBindQuery(&req)) {
			return
		}
		c.JSON(http.StatusOK, gin.H{"message": "Hi, " + req.Name})
	})
	return s, nil
}
