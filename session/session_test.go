package session

import (
	"net/http"
	"testing"
	"time"

	"github.com/alexedwards/scs/v2"
)

// fakeStore is a no-op scs.Store used to assert identity wiring.
type fakeStore struct{}

func (fakeStore) Delete(token string) error                            { return nil }
func (fakeStore) Find(token string) ([]byte, bool, error)             { return nil, false, nil }
func (fakeStore) Commit(token string, b []byte, expiry time.Time) error { return nil }

func TestNewSessionManagerUsesProvidedStore(t *testing.T) {
	store := fakeStore{}

	sm := NewSessionManager(store)

	if sm.Store != store {
		t.Fatalf("expected provided store to be wired, got %#v", sm.Store)
	}
}

func TestNewSessionManagerAppliesSecureCookieDefaults(t *testing.T) {
	sm := NewSessionManager(fakeStore{})

	if !sm.Cookie.HttpOnly {
		t.Error("expected Cookie.HttpOnly to be true")
	}
	if !sm.Cookie.Secure {
		t.Error("expected Cookie.Secure to be true")
	}
	if sm.Cookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("expected SameSite Lax, got %v", sm.Cookie.SameSite)
	}
}

func TestNewSessionManagerOptionsOverrideDefaults(t *testing.T) {
	sm := NewSessionManager(fakeStore{}, WithLifetime(2*time.Hour))

	if sm.Lifetime != 2*time.Hour {
		t.Errorf("expected Lifetime 2h, got %v", sm.Lifetime)
	}
}

var _ scs.Store = fakeStore{}
