package generator

import (
	"fmt"
	"os"
	"path/filepath"
	"text/template"

	"github.com/4Sigma/rum/internal/config"
)

// ScaffoldGenerator generates a complete project structure from templates
type ScaffoldGenerator struct {
	config *config.ScaffoldConfig
}

// NewScaffoldGenerator creates a new scaffold generator
func NewScaffoldGenerator(cfg *config.ScaffoldConfig) *ScaffoldGenerator {
	return &ScaffoldGenerator{config: cfg}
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

	// Create output directory
	outputDir := filepath.Dir(outputPath)
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return fmt.Errorf("creating directory %s: %w", outputDir, err)
	}

	// Read and parse template
	tmpl, err := template.ParseFiles(templatePath)
	if err != nil {
		return fmt.Errorf("parsing template %s: %w", templatePath, err)
	}

	// Create output file
	outFile, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("creating output file %s: %w", outputPath, err)
	}
	defer outFile.Close()

	// Execute template with variables
	if err := tmpl.Execute(outFile, g.config.Variables); err != nil {
		return fmt.Errorf("executing template %s: %w", templatePath, err)
	}

	fmt.Printf("Generated: %s\n", outputPath)
	return nil
}
