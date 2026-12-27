// Package middleware provides HTTP middleware for the WebSocket upgrade handshake.
package middleware

import "net/http"

// Middleware defines the prototype for handshake middlewares.
// A Middleware wraps an http.Handler and returns a new http.Handler.
// It runs on the HTTP request that precedes the WebSocket upgrade, so it
// cannot see individual frames once the connection is established.
type Middleware func(next http.Handler) http.Handler

// Chain applies multiple middlewares to an http.Handler in order.
// Middlewares are applied from first to last (outermost to innermost).
func Chain(h http.Handler, mws ...Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}
