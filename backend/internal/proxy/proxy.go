// Package proxy maps public hostnames to local upstreams.
package proxy

import "context"

// Proxy routes HTTP traffic for a hostname (e.g. "myapp.arjit.space") to an
// upstream address (e.g. "127.0.0.1:49153").
type Proxy interface {
	// AddRoute creates or replaces the route for domain.
	AddRoute(ctx context.Context, domain, upstream string) error
	// RemoveRoute deletes the route for domain. Missing routes are not an error.
	RemoveRoute(ctx context.Context, domain string) error
	// Ping reports whether the proxy can be configured right now.
	Ping(ctx context.Context) error
}
