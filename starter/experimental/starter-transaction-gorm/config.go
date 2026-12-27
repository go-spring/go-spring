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

package StarterTransactionGorm

// gormConfig binds ${spring.transaction.gorm}. It configures the durable,
// gorm-backed transaction-log Store contributed by this starter.
type gormConfig struct {
	// DBRef names the *gormcore.DB bean whose database stores the transaction
	// log. When empty and exactly one *gormcore.DB bean exists, that one is
	// used; when empty and several exist it is a fail-fast error (naming avoids
	// writing the log into the wrong database).
	DBRef string `value:"${db-ref:=}"`
}
