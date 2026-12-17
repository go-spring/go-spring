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
	"fmt"
	"io"
	"time"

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
	s.Engine().GET("/ticks", func(c *gin.Context) {
		count, ok := tickCount(c)
		if !ok {
			return
		}
		// c.Stream writes the SSE headers, then calls the function
		// until it returns false. Each event is flushed, so the
		// client sees it as it is produced rather than with the rest
		// of the response.
		c.Stream(func(w io.Writer) bool {
			for i := 0; i < count; i++ {
				c.SSEvent("tick", gin.H{"seq": i, "tick": fmt.Sprintf("tick-%d", i)})
				// A blank line terminates the event in the wire format.
				_, _ = w.Write([]byte("\n"))
				c.Writer.Flush()
				if i < count-1 {
					time.Sleep(tickEvery)
				}
			}
			return false
		})
	})
	return s, nil
}
