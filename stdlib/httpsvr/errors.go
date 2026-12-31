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

	"go-spring.org/stdlib/jsonflow"
)

// RequestError is an error ReadRequest returns: the request could not be
// read, decoded, bound or validated. It is the caller's mistake, which is
// what an ErrorHandler needs to tell it from a failure to write the response.
type RequestError struct {
	Err error
}

func (e *RequestError) Error() string { return e.Err.Error() }

func (e *RequestError) Unwrap() error { return e.Err }

// IsRequestError reports whether err came from reading the request, through
// any wrapping.
func IsRequestError(err error) bool {
	var re *RequestError
	return errors.As(err, &re)
}

// JSONErrorHandler answers every error with a JSON body of the form
// {"error":"..."}: 400 for a request that could not be read, decoded, bound
// or validated, 500 for anything else. It is the default [ErrorHandler];
// assign a different function to change the error response shape.
func JSONErrorHandler(_ *http.Request, w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	if IsRequestError(err) {
		status = http.StatusBadRequest
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = jsonflow.MarshalWrite(w, map[string]string{"error": err.Error()})
}
