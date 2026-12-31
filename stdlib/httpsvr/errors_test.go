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

package httpsvr

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-spring.org/stdlib/testing/assert"
)

type badRequest struct{}

func (badRequest) Bind(*http.Request) error { return nil }
func (badRequest) Validate() error          { return errors.New("name is required") }

func TestReadRequestErrorsAreRequestErrors(t *testing.T) {
	err := ReadRequest(httptest.NewRequest(http.MethodGet, "/", nil), badRequest{})
	assert.That(t, err).NotNil()
	assert.That(t, IsRequestError(err)).True()
	assert.That(t, err.Error()).Equal("validate error: name is required")
	assert.That(t, IsRequestError(errors.New("encode response"))).False()
}

func TestJSONErrorHandler(t *testing.T) {
	rec := httptest.NewRecorder()
	JSONErrorHandler(nil, rec, ReadRequest(httptest.NewRequest(http.MethodGet, "/", nil), badRequest{}))
	assert.That(t, rec.Code).Equal(http.StatusBadRequest)
	assert.That(t, rec.Header().Get("Content-Type")).Equal("application/json; charset=utf-8")
	assert.That(t, strings.TrimSpace(rec.Body.String())).Equal(`{"error":"validate error: name is required"}`)

	rec = httptest.NewRecorder()
	JSONErrorHandler(nil, rec, errors.New("encode response: broken pipe"))
	assert.That(t, rec.Code).Equal(http.StatusInternalServerError)
	assert.That(t, strings.TrimSpace(rec.Body.String())).Equal(`{"error":"encode response: broken pipe"}`)

	// jsonflow defaults: no HTML escaping and no trailing newline.
	rec = httptest.NewRecorder()
	JSONErrorHandler(nil, rec, errors.New("a<b&c"))
	assert.That(t, rec.Body.String()).Equal(`{"error":"a<b&c"}`)
}
