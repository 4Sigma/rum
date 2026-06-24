package config

import (
	"errors"
	"os"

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
	TemplateDir   string               `yaml:"template_dir"`
	OutputDir     string               `yaml:"output_dir"`
	Force         bool                 `yaml:"force"`
	Variables     map[string]string    `yaml:"variables"`
	OneTimeFiles  []string             `yaml:"one_time_files,omitempty"` // Files to generate only once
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
