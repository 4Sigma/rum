package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"

	"gopkg.in/yaml.v3"
)

const DefaultConfigFile = "rum.yaml"

var (
	ErrConfigNotFound = errors.New("rum.yaml not found")
	ErrConfigParse    = errors.New("failed to parse rum.yaml")
)

// Config is the root configuration structure for rum.yaml.
// It's designed to be extensible for future components.
type Config struct {
	Templates *TemplatesConfig `yaml:"templates,omitempty"`
	Scaffold  *ScaffoldConfig  `yaml:"scaffold,omitempty"`
}

// TemplatesConfig holds configuration for template generation.
type TemplatesConfig struct {
	// Root is the directory where templates_gen.go will be generated
	// Templates dirs are relative to this root
	Root    string `yaml:"root"`
	Package string `yaml:"package"`
	// Dirs contains glob patterns for template directories (e.g., "templates/**/*.tmpl")
	Dirs []string `yaml:"dirs"`
}

// BackendConfig holds backend-specific configuration
type BackendConfig struct {
	GoVersion     string `yaml:"GoVersion"`
	AlpineVersion string `yaml:"AlpineVersion"`
}

// DockerComposeConfig holds docker-compose specific configuration
type DockerComposeConfig struct {
	PostgreSQLVersion string `yaml:"PostgreSQLVersion"`
}

// ScaffoldConfig holds configuration for project scaffolding
type ScaffoldConfig struct {
	Backend       *BackendConfig       `yaml:"backend,omitempty"`
	DockerCompose *DockerComposeConfig `yaml:"docker_compose,omitempty"`
	Enabled       bool                 `yaml:"enabled"`
	// TemplateDir overrides the embedded templates (template development).
	TemplateDir string `yaml:"template_dir,omitempty"`
	// OutputDir is the project root; a relative path is resolved against the
	// directory of the config file by the CLI.
	OutputDir string            `yaml:"output_dir"`
	Variables map[string]string `yaml:"variables"`
	Features  *FeaturesConfig   `yaml:"features,omitempty"`
}

// Auth methods accepted under features.auth.
const (
	AuthSession = "session"
	AuthAPIKey  = "apikey"
)

// FeaturesConfig selects the optional parts of a scaffolded project.
type FeaturesConfig struct {
	GraphQL       bool     `yaml:"graphql"`
	Subscriptions bool     `yaml:"subscriptions"`
	Auth          []string `yaml:"auth"`
}

// UnmarshalYAML rejects unknown keys: a typo (or an unsupported feature such
// as openapi) must fail loudly instead of silently generating less.
func (f *FeaturesConfig) UnmarshalYAML(n *yaml.Node) error {
	raw, err := yaml.Marshal(n)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	type plain FeaturesConfig
	return dec.Decode((*plain)(f))
}

// HasAuth reports whether method is enabled under features.auth.
func (f *FeaturesConfig) HasAuth(method string) bool {
	return f != nil && slices.Contains(f.Auth, method)
}

// Validate checks the scaffold configuration for inconsistent feature flags.
func (c *ScaffoldConfig) Validate() error {
	f := c.Features
	if f == nil {
		return nil
	}

	var errs []error
	seen := make(map[string]bool, len(f.Auth))
	for _, m := range f.Auth {
		switch {
		case m != AuthSession && m != AuthAPIKey:
			errs = append(errs, fmt.Errorf("features.auth: unknown method %q (want %q or %q)", m, AuthSession, AuthAPIKey))
		case seen[m]:
			errs = append(errs, fmt.Errorf("features.auth: duplicate method %q", m))
		}
		seen[m] = true
	}
	if f.Subscriptions && !f.GraphQL {
		errs = append(errs, errors.New("features.subscriptions requires features.graphql"))
	}
	if f.Subscriptions && !f.HasAuth(AuthSession) {
		errs = append(errs, fmt.Errorf("features.subscriptions requires %q in features.auth: WebSocket connections authenticate with the session cookie", AuthSession))
	}
	return errors.Join(errs...)
}

// Load reads and parses the rum.yaml configuration file.
func Load(path string) (*Config, error) {
	if path == "" {
		path = DefaultConfigFile
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, ErrConfigNotFound
		}
		return nil, err
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, errors.Join(ErrConfigParse, err)
	}

	return &cfg, nil
}

// HasTemplates returns true if templates configuration is present.
func (c *Config) HasTemplates() bool {
	return c.Templates != nil && len(c.Templates.Dirs) > 0
}

// HasScaffold returns true if scaffold configuration is present and enabled.
func (c *Config) HasScaffold() bool {
	return c.Scaffold != nil && c.Scaffold.Enabled
}
