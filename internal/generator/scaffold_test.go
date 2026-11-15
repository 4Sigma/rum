package generator

import (
	"github.com/4Sigma/rum/templates"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
			if _, err := NewScaffoldGenerator(cfg).Generate(); err != nil {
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

func TestScaffoldOwnership(t *testing.T) {
	tmplDir := writeTemplates(t, map[string]string{
		"user.txt.tmpl":       "user v1 {{.AppName}}\n",
		"web/x_gen.go.tmpl":   "package web\n\nconst v = 1\n",
		"web/gql_gen.go.tmpl": "{{if .Features.GraphQL}}package web\n\nconst gql = 1\n{{end}}",
	})
	out := t.TempDir()
	cfg := &config.ScaffoldConfig{
		TemplateDir: tmplDir,
		OutputDir:   out,
		Variables:   map[string]string{"AppName": "demo"},
		Features:    &config.FeaturesConfig{GraphQL: true},
	}
	run := func() *Result {
		t.Helper()
		res, err := NewScaffoldGenerator(cfg).Generate()
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(out, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	res := run()
	if len(res.Created) != 3 || res.ProjectExisted {
		t.Fatalf("first run: %+v", res)
	}
	if got := read("web/x_gen.go"); !strings.HasPrefix(got, genHeader) {
		t.Errorf("generated file lacks the header:\n%s", got)
	}

	// Nothing changed in the config: nothing is touched.
	if res := run(); len(res.Created)+len(res.Updated)+len(res.Deleted) != 0 || res.Unchanged != 3 {
		t.Errorf("second run not idempotent: %+v", res)
	}

	// rum-owned files are restored, user-owned ones are left alone.
	write("web/x_gen.go", "tampered")
	write("user.txt", "user edit\n")
	res = run()
	if !slices.Equal(res.Updated, []string{"web/x_gen.go"}) {
		t.Errorf("third run: %+v", res)
	}
	if got := read("web/x_gen.go"); !strings.HasPrefix(got, genHeader) {
		t.Errorf("x_gen.go not restored: %q", got)
	}
	if got := read("user.txt"); got != "user edit\n" {
		t.Errorf("user file overwritten: %q", got)
	}

	// A feature turned off removes its rum-owned file, and only that.
	cfg.Features = nil
	if res := run(); !slices.Equal(res.Deleted, []string{"web/gql_gen.go"}) {
		t.Errorf("feature off: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(out, "web/gql_gen.go")); !os.IsNotExist(err) {
		t.Errorf("gql_gen.go still exists: %v", err)
	}
}

func sorted(s []string) []string {
	s = slices.Clone(s)
	slices.Sort(s)
	return s
}

// The embedded templates must render for every feature combination, produce
// valid Go, and be stable across re-runs.
func TestEmbeddedTemplatesIdempotent(t *testing.T) {
	for name, f := range map[string]*config.FeaturesConfig{
		"none": nil,
		"all":  {GraphQL: true, Subscriptions: true, Auth: []string{"session", "apikey"}},
		"api":  {Auth: []string{"apikey"}},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := &config.ScaffoldConfig{
				OutputDir: t.TempDir(),
				Variables: map[string]string{"Module": "example.com/app", "AppName": "app"},
				Features:  f,
			}
			// rum init leaves a rum.yaml behind: that alone is not a project.
			if err := os.WriteFile(filepath.Join(cfg.OutputDir, config.DefaultConfigFile), []byte("scaffold: {}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			first, err := NewScaffoldGenerator(cfg).Generate()
			if err != nil {
				t.Fatal(err)
			}
			if first.ProjectExisted {
				t.Error("first scaffold next to a lone rum.yaml reported an existing project")
			}
			res, err := NewScaffoldGenerator(cfg).Generate()
			if err != nil {
				t.Fatal(err)
			}
			if !res.ProjectExisted || len(res.Created)+len(res.Updated)+len(res.Deleted) != 0 {
				t.Errorf("re-run changed files: %+v", res)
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

func TestHeaderOwnedAndDiff(t *testing.T) {
	tmplDir := writeTemplates(t, map[string]string{
		"owned.yml.tmpl":    "# " + ownedMarker + "\nv: 1\n",
		"user.txt.tmpl":     "user v1\n",
		"extra.txt.tmpl":    "extra\n",
		"backend/.env.tmpl": "{{.EnvPrefix}}_DB_PASSWORD={{.DBPassword}}\n",
	})
	out := t.TempDir()
	cfg := &config.ScaffoldConfig{TemplateDir: tmplDir, OutputDir: out, Variables: map[string]string{"AppName": "demo"}}
	gen := NewScaffoldGenerator(cfg)
	if _, err := gen.Generate(); err != nil {
		t.Fatal(err)
	}
	// Unset DBPassword must not make a re-run differ.
	if res, _ := gen.Generate(); len(res.Created)+len(res.Updated)+len(res.Deleted) != 0 {
		t.Fatalf("re-run not idempotent: %+v", res)
	}

	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(out, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("owned.yml", "# "+ownedMarker+"\nv: tampered\n")
	write("user.txt", "user edit\n")
	if err := os.Remove(filepath.Join(out, "extra.txt")); err != nil {
		t.Fatal(err)
	}

	d, err := gen.Diff()
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(d.Dir)
	if !slices.Equal(d.Changed, []string{"user.txt"}) || !slices.Equal(d.Missing, []string{"extra.txt"}) {
		t.Errorf("diff = %+v", d)
	}
	if b, _ := os.ReadFile(filepath.Join(out, "user.txt")); string(b) != "user edit\n" {
		t.Errorf("diff wrote into the project: %q", b)
	}
	if _, err := os.Stat(filepath.Join(out, "extra.txt")); !os.IsNotExist(err) {
		t.Error("diff created a missing file in the project")
	}

	res, err := gen.Generate()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Updated, []string{"owned.yml"}) || !slices.Equal(res.Created, []string{"extra.txt"}) {
		t.Errorf("generate after tamper: %+v", res)
	}
}

func TestNoOverrideFileGenerated(t *testing.T) {
	fs.WalkDir(templates.FS, "project", func(p string, d fs.DirEntry, err error) error {
		if strings.Contains(p, "docker-compose.override") {
			t.Errorf("template %s would create the user's compose override", p)
		}
		return nil
	})
}
