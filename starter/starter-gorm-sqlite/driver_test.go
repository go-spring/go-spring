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

package StarterGormSQLite

import (
	"context"
	"testing"

	"go-spring.org/cloud/governance/dataplane/outbound"
	"go-spring.org/spring/gs"
	gormcore "go-spring.org/starter-gorm"
)

// recordingDriver delegates to DefaultDriver and records the instance names it
// was asked to create.
type recordingDriver struct{ names []string }

func (d *recordingDriver) CreateClient(ctx context.Context, name string, c Config, runtime *outbound.Runtime) (*gormcore.DB, error) {
	d.names = append(d.names, name)
	return (DefaultDriver{}).CreateClient(ctx, name, c, runtime)
}

// TestDriverSelection pins the per-instance ${driver} selection: the entry
// naming "corp" is built through that Driver bean, the other entry uses the
// bundled DefaultDriver, and the custom driver may wrap DefaultDriver.
func TestDriverSelection(t *testing.T) {
	var drv recordingDriver
	gs.Configure(func(app gs.App) {
		app.Property("spring.gorm.mem.backend", "sqlite")
		app.Property("spring.gorm.mem.file", ":memory:")
		app.Property("spring.gorm.mem.driver", "corp")
		app.Property("spring.gorm.audit.backend", "sqlite")
		app.Property("spring.gorm.audit.file", ":memory:")
		app.Property("spring.gorm.audit.driver", "DefaultDriver")
		app.Provide(func() Driver { return &drv }).Name("corp")
	}).RunTest(t, func(s *struct {
		Mem   *gormcore.DB `autowire:"mem"`
		Audit *gormcore.DB `autowire:"audit"`
	}) {
		if s.Mem == nil || s.Audit == nil {
			t.Fatalf("both entries must resolve, got %v, %v", s.Mem, s.Audit)
		}
		if len(drv.names) != 1 || drv.names[0] != "mem" {
			t.Fatalf("custom driver must build only the mem entry, got %v", drv.names)
		}
		if err := gormcore.Ping(context.Background(), s.Mem.DB); err != nil {
			t.Fatalf("mem must ping: %v", err)
		}
		if err := gormcore.Ping(context.Background(), s.Audit.DB); err != nil {
			t.Fatalf("audit must ping: %v", err)
		}
	})
}
