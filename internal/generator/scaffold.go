package generator

import (
	"bytes"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"unicode"

	"github.com/4Sigma/rum/internal/config"
)

// TemplateData holds all the data passed to templates
type TemplateData struct {
	// Project configuration
	Module             string
	AppName            string
	AppDescription     string
	AppLongDescription string
	License            string

	// Database configuration
	DBUser     string
	DBPassword string
	DBName     string

	// Security configuration
	JWTSecret string

	// Version configuration
	GoVersion         string
	AlpineVersion     string
	PostgreSQLVersion string

	// EnvPrefix is AppName as an environment variable prefix (my-app -> MY_APP).
	EnvPrefix string
	// APIKeyPrefix is AppName as an API key prefix, which apikey requires to
	// match ^[a-z][a-z0-9]{0,15}$.
	APIKeyPrefix string
	Features     Features
}

// Features exposes the enabled features to templates as plain booleans.
// A template that renders to nothing but whitespace is not written, so a
// feature-specific file is simply wrapped in {{if .Features.X}}...{{end}}.
type Features struct {
	GraphQL       bool
	Subscriptions bool
	Session       bool
	APIKey        bool
	Auth          bool // any authentication method
}

// ScaffoldGenerator generates a complete project structure from templates
type ScaffoldGenerator struct {
	config       *config.ScaffoldConfig
	oneTimeFiles map[string]bool // Files to generate only if they don't exist
}

// NewScaffoldGenerator creates a new scaffold generator
func NewScaffoldGenerator(cfg *config.ScaffoldConfig) *ScaffoldGenerator {
	// Initialize list of one-time files (generated only if they don't exist)
	oneTimeFiles := map[string]bool{
		"backend/sqlc.yaml": true, // Default one-time file
		"backend/.env":      true, // Holds dev secrets
	}

	// Add configured one-time files
	for _, file := range cfg.OneTimeFiles {
		oneTimeFiles[file] = true
	}

	return &ScaffoldGenerator{
		config:       cfg,
		oneTimeFiles: oneTimeFiles,
	}
}

// Generate creates the project structure
func (g *ScaffoldGenerator) Generate() error {
	// Ensure output directory doesn't exist or is empty
	if err := g.validateOutputDir(); err != nil {
		return fmt.Errorf("output directory validation failed: %w", err)
	}

	// Walk through template directory
	return filepath.Walk(g.config.TemplateDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Skip directories
		if info.IsDir() {
			return nil
		}

		// Process only .tmpl files
		if filepath.Ext(path) != ".tmpl" {
			return nil
		}

		return g.processTemplate(path)
	})
}

// validateOutputDir ensures the output directory is valid
func (g *ScaffoldGenerator) validateOutputDir() error {
	info, err := os.Stat(g.config.OutputDir)
	if os.IsNotExist(err) {
		// Directory doesn't exist, that's fine
		return nil
	}
	if err != nil {
		return err
	}

	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", g.config.OutputDir)
	}

	// Check if directory is empty
	entries, err := os.ReadDir(g.config.OutputDir)
	if err != nil {
		return err
	}

	if len(entries) > 0 && !g.config.Force {
		return fmt.Errorf("output directory %s is not empty (use --force to override)", g.config.OutputDir)
	}

	return nil
}

// processTemplate processes a single template file
func (g *ScaffoldGenerator) processTemplate(templatePath string) error {
	// Calculate relative path from template dir
	relPath, err := filepath.Rel(g.config.TemplateDir, templatePath)
	if err != nil {
		return err
	}

	// Remove .tmpl extension for output file
	outputRelPath := relPath[:len(relPath)-len(".tmpl")]
	outputPath := filepath.Join(g.config.OutputDir, outputRelPath)

	// Check if this is a one-time file
	if g.oneTimeFiles[outputRelPath] {
		// Check if file already exists
		if _, err := os.Stat(outputPath); err == nil {
			// File exists, skip it
			fmt.Printf("Skipped (already exists): %s\n", outputPath)
			return nil
		}
	}

	tmpl, err := template.ParseFiles(templatePath)
	if err != nil {
		return fmt.Errorf("parsing template %s: %w", templatePath, err)
	}

	var rendered bytes.Buffer
	if err := tmpl.Execute(&rendered, g.buildTemplateData()); err != nil {
		return fmt.Errorf("executing template %s: %w", templatePath, err)
	}

	if strings.TrimSpace(rendered.String()) == "" {
		fmt.Printf("Skipped (feature off): %s\n", outputPath)
		return nil
	}

	content := rendered.Bytes()
	if filepath.Ext(outputPath) == ".go" {
		// Conditional blocks make exact whitespace in .go templates impractical.
		if content, err = format.Source(content); err != nil {
			return fmt.Errorf("formatting %s: %w", templatePath, err)
		}
	}

	outputDir := filepath.Dir(outputPath)
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return fmt.Errorf("creating directory %s: %w", outputDir, err)
	}
	if err := os.WriteFile(outputPath, content, 0644); err != nil {
		return fmt.Errorf("writing output file %s: %w", outputPath, err)
	}

	fmt.Printf("Generated: %s\n", outputPath)
	return nil
}

// buildTemplateData constructs the template data from configuration
func (g *ScaffoldGenerator) buildTemplateData() *TemplateData {
	data := &TemplateData{
		// Default versions
		GoVersion:         "1.25",
		AlpineVersion:     "3.22",
		PostgreSQLVersion: "17",
	}

	// Load from variables map
	if g.config.Variables != nil {
		if v, ok := g.config.Variables["Module"]; ok {
			data.Module = v
		}
		if v, ok := g.config.Variables["AppName"]; ok {
			data.AppName = v
		}
		if v, ok := g.config.Variables["AppDescription"]; ok {
			data.AppDescription = v
		}
		if v, ok := g.config.Variables["AppLongDescription"]; ok {
			data.AppLongDescription = v
		}
		if v, ok := g.config.Variables["License"]; ok {
			data.License = v
		}
		if v, ok := g.config.Variables["DBUser"]; ok {
			data.DBUser = v
		}
		if v, ok := g.config.Variables["DBPassword"]; ok {
			data.DBPassword = v
		}
		if v, ok := g.config.Variables["DBName"]; ok {
			data.DBName = v
		}
		if v, ok := g.config.Variables["JWTSecret"]; ok {
			data.JWTSecret = v
		}
	}

	// Override with backend config if present
	if g.config.Backend != nil {
		if g.config.Backend.GoVersion != "" {
			data.GoVersion = g.config.Backend.GoVersion
		}
		if g.config.Backend.AlpineVersion != "" {
			data.AlpineVersion = g.config.Backend.AlpineVersion
		}
	}

	// Override with docker-compose config if present
	if g.config.DockerCompose != nil {
		if g.config.DockerCompose.PostgreSQLVersion != "" {
			data.PostgreSQLVersion = g.config.DockerCompose.PostgreSQLVersion
		}
	}

	data.EnvPrefix = envPrefix(data.AppName)
	data.APIKeyPrefix = apiKeyPrefix(data.AppName)
	if f := g.config.Features; f != nil {
		data.Features = Features{
			GraphQL:       f.GraphQL,
			Subscriptions: f.Subscriptions,
			Session:       f.HasAuth(config.AuthSession),
			APIKey:        f.HasAuth(config.AuthAPIKey),
		}
		data.Features.Auth = data.Features.Session || data.Features.APIKey
	}

	return data
}

func envPrefix(appName string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToUpper(r)
		}
		return '_'
	}, appName)
}

func apiKeyPrefix(appName string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(appName) {
		isLetter := r >= 'a' && r <= 'z'
		isDigit := r >= '0' && r <= '9'
		if isLetter || (isDigit && b.Len() > 0) {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "app"
	}
	return b.String()[:min(b.Len(), 16)]
}
