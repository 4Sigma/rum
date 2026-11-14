package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadScaffold(t *testing.T, yamlBody string) (*Config, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rum.yaml")
	if err := os.WriteFile(path, []byte("scaffold:\n  enabled: true\n"+yamlBody), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

func TestScaffoldValidate(t *testing.T) {
	tests := []struct {
		name     string
		features *FeaturesConfig
		wantErr  string
	}{
		{name: "no features"},
		{name: "graphql only", features: &FeaturesConfig{GraphQL: true}},
		{name: "full", features: &FeaturesConfig{GraphQL: true, Subscriptions: true, Auth: []string{"session", "apikey"}}},
		{name: "apikey only", features: &FeaturesConfig{Auth: []string{"apikey"}}},
		{
			name:     "subscriptions without graphql",
			features: &FeaturesConfig{Subscriptions: true, Auth: []string{"session"}},
			wantErr:  "subscriptions requires features.graphql",
		},
		{
			name:     "subscriptions without session",
			features: &FeaturesConfig{GraphQL: true, Subscriptions: true, Auth: []string{"apikey"}},
			wantErr:  `requires "session"`,
		},
		{
			name:     "unknown auth value",
			features: &FeaturesConfig{Auth: []string{"jwt"}},
			wantErr:  `unknown method "jwt"`,
		},
		{
			name:     "duplicate auth value",
			features: &FeaturesConfig{Auth: []string{"session", "session"}},
			wantErr:  `duplicate method "session"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := (&ScaffoldConfig{Features: tt.features}).Validate()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want containing %q", err, tt.wantErr)
			}
		})
	}
}

func TestScaffoldValidateJoinsErrors(t *testing.T) {
	err := (&ScaffoldConfig{Features: &FeaturesConfig{Subscriptions: true, Auth: []string{"jwt"}}}).Validate()
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"unknown method", "requires features.graphql", `requires "session"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q missing %q", err, want)
		}
	}
}

func TestFeaturesUnknownKey(t *testing.T) {
	_, err := loadScaffold(t, "  features:\n    graphql: true\n    openapi: true\n")
	if !errors.Is(err, ErrConfigParse) || !strings.Contains(err.Error(), "openapi") {
		t.Fatalf("error = %v, want ErrConfigParse mentioning openapi", err)
	}
}

func TestFeaturesLoad(t *testing.T) {
	cfg, err := loadScaffold(t, "  features:\n    graphql: true\n    subscriptions: true\n    auth: [session, apikey]\n")
	if err != nil {
		t.Fatal(err)
	}
	f := cfg.Scaffold.Features
	if !f.GraphQL || !f.Subscriptions || !f.HasAuth(AuthSession) || !f.HasAuth(AuthAPIKey) {
		t.Errorf("features not loaded: %+v", f)
	}
	if err := cfg.Scaffold.Validate(); err != nil {
		t.Errorf("Validate: %v", err)
	}
}
