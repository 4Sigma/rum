package generator

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/4Sigma/rum/internal/config"
)

func writeTemplates(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestScaffoldSkipsEmptyOutput(t *testing.T) {
	tmplDir := writeTemplates(t, map[string]string{
		"always.txt.tmpl":      "hello {{.AppName}}\n",
		"sub/graphql.txt.tmpl": "{{if .Features.GraphQL}}gql{{end}}\n",
		"sub/apikey.txt.tmpl":  "{{if .Features.APIKey}}key{{end}}\n",
	})

	tests := []struct {
		name     string
		features *config.FeaturesConfig
		want     map[string]bool
	}{
		{"no features", nil, map[string]bool{"always.txt": true, "sub/graphql.txt": false, "sub/apikey.txt": false}},
		{"graphql", &config.FeaturesConfig{GraphQL: true}, map[string]bool{"always.txt": true, "sub/graphql.txt": true, "sub/apikey.txt": false}},
		{"apikey", &config.FeaturesConfig{Auth: []string{"apikey"}}, map[string]bool{"always.txt": true, "sub/graphql.txt": false, "sub/apikey.txt": true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := t.TempDir()
			cfg := &config.ScaffoldConfig{
				TemplateDir: tmplDir,
				OutputDir:   out,
				Variables:   map[string]string{"AppName": "demo"},
				Features:    tt.features,
			}
			if err := NewScaffoldGenerator(cfg).Generate(); err != nil {
				t.Fatal(err)
			}
			for file, wantExists := range tt.want {
				_, err := os.Stat(filepath.Join(out, file))
				if gotExists := err == nil; gotExists != wantExists {
					t.Errorf("%s exists = %v, want %v", file, gotExists, wantExists)
				}
			}
		})
	}
}

func TestBuildTemplateDataFeatures(t *testing.T) {
	cfg := &config.ScaffoldConfig{
		Variables: map[string]string{"AppName": "my-app"},
		Features:  &config.FeaturesConfig{GraphQL: true, Subscriptions: true, Auth: []string{"session"}},
	}
	data := NewScaffoldGenerator(cfg).buildTemplateData()

	want := Features{GraphQL: true, Subscriptions: true, Session: true, Auth: true}
	if data.Features != want {
		t.Errorf("Features = %+v, want %+v", data.Features, want)
	}
	if data.EnvPrefix != "MY_APP" {
		t.Errorf("EnvPrefix = %q, want MY_APP", data.EnvPrefix)
	}
}
