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
	"bytes"
	"context"
	"io"
	"mime"
	"net/http"
	"strconv"

	"go-spring.org/stdlib/ctxcache"
	"go-spring.org/stdlib/errutil"
	"go-spring.org/stdlib/goutil"
	"go-spring.org/stdlib/jsonflow"
)

// ErrorHandler is the default handler for reporting errors back to the client.
// It defaults to [JSONErrorHandler]: 400 with a JSON body for a request that
// could not be read, decoded, bound or validated, 500 with a JSON body for
// anything else. Assign your own to change the error response shape.
var ErrorHandler = JSONErrorHandler

// RequestObject defines the interface that all request types must implement.
type RequestObject interface {
	// Bind binds query/path parameters to the struct.
	Bind(*http.Request) error
	// Validate validates the parameters.
	Validate() error
}

// shouldParseBody determines whether the incoming HTTP method
// is expected to carry a request body that should be parsed.
func shouldParseBody(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch:
		return true
	default:
		return false
	}
}

// ReadBody reads the request body into a byte slice.
// Users can customize the ReadBody function.
var ReadBody = func(r *http.Request) ([]byte, error) {
	const maxBodySize = int64(10 << 20) // 10 MB is a lot of text
	defer func() { _ = r.Body.Close() }()

	reader := io.LimitReader(r.Body, maxBodySize+1)
	b, err := io.ReadAll(reader)
	if err != nil {
		return nil, errutil.Explain(err, "read body error")
	}
	if int64(len(b)) > maxBodySize {
		return nil, errutil.Explain(nil, "body too large")
	}
	return b, nil
}

// decodeBody reads and decodes the request body into the given
// RequestObject based on Content-Type.
func decodeBody(r *http.Request, i RequestObject) error {

	b, err := ReadBody(r)
	if err != nil {
		return err
	}

	contentType := r.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(contentType)

	var asJSON bool
	switch mediaType {
	case "application/json":
		asJSON = true
	case "application/x-www-form-urlencoded":
		asJSON = false
	default:
		if b = bytes.TrimSpace(b); len(b) == 0 {
			return nil
		}
		if b[0] == '{' || b[0] == '[' { // Looks like JSON
			asJSON = true
		} else {
			asJSON = false
		}
	}

	if asJSON {
		d := jsonflow.NewDecoder(bytes.NewReader(b))
		v, ok := i.(interface {
			DecodeJSON(d jsonflow.Decoder) error
		})
		if !ok {
			return errutil.Explain(nil, "decode json error: not a DecodeJSON implementer")
		}
		if err = v.DecodeJSON(d); err != nil {
			return errutil.Explain(err, "json decode error")
		}
		if err = jsonflow.DecodeEOF(d); err != nil {
			return errutil.Explain(err, "json decode error")
		}
	} else {
		v, ok := i.(interface{ DecodeForm(b []byte) error })
		if !ok {
			return errutil.Explain(nil, "decode form error: not a DecodeForm implementer")
		}
		if err = v.DecodeForm(b); err != nil {
			return errutil.Explain(err, "decode form error")
		}
	}

	return nil
}

// ReadRequest parses the request body based on Content-Type and
// decodes it into the given RequestObject.
// ReadRequest decodes the body, binds and validates. Every error it returns
// is a *RequestError, so an ErrorHandler can tell the caller's mistake from
// its own.
func ReadRequest(r *http.Request, i RequestObject) error {

	// Only parse body for methods that typically include a body
	if shouldParseBody(r.Method) {
		if err := decodeBody(r, i); err != nil {
			return &RequestError{Err: err}
		}
	}

	// Bind fields
	if err := i.Bind(r); err != nil {
		return &RequestError{Err: errutil.Explain(err, "bind fields error")}
	}

	// Validate fields
	if err := i.Validate(); err != nil {
		return &RequestError{Err: errutil.Explain(err, "validate error")}
	}
	return nil
}

// JSONHandler is the business function wrapped by HandleJSON: it receives
// the decoded request and returns the response to marshal as JSON.
type JSONHandler[Req any, Resp any] func(context.Context, Req) Resp

// HandleJSON wraps a JSONHandler into an http.HandlerFunc to handle JSON requests.
func HandleJSON[Req RequestObject, Resp any](w http.ResponseWriter, r *http.Request,
	req Req, h JSONHandler[Req, Resp]) {

	if err := ReadRequest(r, req); err != nil {
		ErrorHandler(r, w, err)
		return
	}

	ctx, cancel := ctxcache.Init(r.Context())
	defer cancel()

	w.Header().Set("Content-Type", "application/json")
	resp := h(ctx, req)

	if err := jsonflow.MarshalWrite(w, resp); err != nil {
		ErrorHandler(r, w, err)
	}
}

// Event represents an SSE (Server-Sent Event) with optional
// ID, event type, data, and retry interval.
type Event[T any] struct {
	id    *string
	event *string
	data  T
	retry *int
}

// NewEvent creates a new Event instance.
func NewEvent[T any]() *Event[T] {
	return &Event[T]{}
}

// ID sets the ID of the SSE event.
func (e *Event[T]) ID(id string) *Event[T] {
	e.id = &id
	return e
}

// Event sets the event type of the SSE event.
func (e *Event[T]) Event(event string) *Event[T] {
	e.event = &event
	return e
}

// Data sets the data of the SSE event.
func (e *Event[T]) Data(data T) *Event[T] {
	e.data = data
	return e
}

// Retry sets the retry interval of the SSE event.
func (e *Event[T]) Retry(retry int) *Event[T] {
	e.retry = &retry
	return e
}

// HasID returns true if the SSE event has an ID.
func (e *Event[T]) HasID() bool {
	return e.id != nil
}

// GetID returns the ID of the SSE event.
func (e *Event[T]) GetID() string {
	return *e.id
}

// HasEvent returns true if the SSE event has an event type.
func (e *Event[T]) HasEvent() bool {
	return e.event != nil
}

// GetEvent returns the event type of the SSE event.
func (e *Event[T]) GetEvent() string {
	return *e.event
}

// GetData returns the data of the SSE event.
func (e *Event[T]) GetData() any {
	return e.data
}

// HasRetry returns true if the SSE event has a retry interval.
func (e *Event[T]) HasRetry() bool {
	return e.retry != nil
}

// GetRetry returns the retry interval of the SSE event.
func (e *Event[T]) GetRetry() int {
	return *e.retry
}

// StreamHandler is the business function wrapped by HandleStream: it pushes
// SSE events onto the responses channel and returns when the stream is over.
type StreamHandler[Req any, Resp any] func(context.Context, Req, chan<- Resp)

// HandleStream wraps a StreamHandler into an http.HandlerFunc to
// handle streaming requests using Server-Sent Events (SSE).
func HandleStream[Req RequestObject, Resp *Event[T], T any](w http.ResponseWriter,
	r *http.Request, req Req, h StreamHandler[Req, Resp]) {

	// Ensure the response writer supports flushing (required for SSE)
	flusher, ok := w.(http.Flusher)
	if !ok {
		err := errutil.Explain(nil, "streaming not supported")
		ErrorHandler(r, w, err)
		return
	}

	if err := ReadRequest(r, req); err != nil {
		ErrorHandler(r, w, err)
		return
	}

	// Set response headers for SSE before the writer goroutine starts,
	// so no write can race the header map.
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	done := make(chan struct{})
	responses := make(chan Resp)

	// Known issue: the error paths below still call ErrorHandler after the
	// SSE response has started. The status is already committed then, so
	// JSONErrorHandler cannot change it and appends its JSON body into the
	// event stream, corrupting the frames (a failed jsonflow.MarshalWrite has
	// already written "data: "). Errors at this stage also have no observation
	// hook. Left unchanged for now; the intended fix is to serialize each
	// frame before writing, terminate the stream on error, cancel the producer,
	// and report through a separate stream-error hook instead of ErrorHandler.
	goutil.Go(r.Context(), func(ctx context.Context) {
		defer close(done)
		var res *Event[T]
		for res = range responses {

			// Once the client is gone, stop writing but keep draining the
			// channel so the producer never blocks on an unread send.
			if r.Context().Err() != nil {
				continue
			}

			if res.HasID() {
				if _, err := w.Write([]byte("id: " + res.GetID() + "\n")); err != nil {
					ErrorHandler(r, w, err)
					continue
				}
			}

			if res.HasEvent() {
				if _, err := w.Write([]byte("event: " + res.GetEvent() + "\n")); err != nil {
					ErrorHandler(r, w, err)
					continue
				}
			}

			if res.HasRetry() {
				if _, err := w.Write([]byte("retry: " + strconv.Itoa(res.GetRetry()) + "\n")); err != nil {
					ErrorHandler(r, w, err)
					continue
				}
			}

			if _, err := w.Write([]byte("data: ")); err != nil {
				ErrorHandler(r, w, err)
				continue
			}
			if err := jsonflow.MarshalWrite(w, res.GetData()); err != nil {
				ErrorHandler(r, w, err)
				continue
			}

			// A blank line terminates the event frame; without it,
			// spec-compliant clients never dispatch the event.
			if _, err := w.Write([]byte("\n\n")); err != nil {
				ErrorHandler(r, w, err)
				continue
			}
			flusher.Flush()
		}
	}, goutil.InheritCancel)

	ctx, cancel := ctxcache.Init(r.Context())
	defer cancel()

	func() {
		defer close(responses)
		h(ctx, req, responses)
	}()

	<-done
}
