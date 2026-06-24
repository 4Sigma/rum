// Package session provides a secure-default preset for github.com/alexedwards/scs.
//
// It is deliberately thin: NewSessionManager returns the real *scs.SessionManager
// so callers keep the full scs API. This package adds no wrapper type and no
// runtime contract — it only removes the repeated, easy-to-get-wrong security
// configuration. Pick your own scs.Store (redis, postgres, memory, ...).
package session

import (
	"net/http"
	"time"

	"github.com/alexedwards/scs/v2"
)

// Option mutates a *scs.SessionManager. It intentionally exposes the upstream
// type so callers can tweak anything scs supports without a bespoke API.
type Option func(*scs.SessionManager)

// WithLifetime sets the absolute session lifetime.
func WithLifetime(d time.Duration) Option {
	return func(sm *scs.SessionManager) { sm.Lifetime = d }
}

// NewSessionManager returns an *scs.SessionManager backed by store, with secure
// cookie defaults applied. Passing the store is mandatory: scs.New defaults to
// an in-memory store, which is unsafe for production and multi-instance deploys.
func NewSessionManager(store scs.Store, opts ...Option) *scs.SessionManager {
	sm := scs.New()
	sm.Store = store

	sm.Cookie.HttpOnly = true
	sm.Cookie.Secure = true
	sm.Cookie.SameSite = http.SameSiteLaxMode

	for _, opt := range opts {
		opt(sm)
	}
	return sm
}
