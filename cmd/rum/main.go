package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/4Sigma/rum/internal/config"
	"github.com/4Sigma/rum/internal/generator"
)

var (
	version = "dev"
	cfgFile string
)

func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

var rootCmd = &cobra.Command{
	Use:     "rum",
	Short:   "Rum - Code generation toolkit and http framework for Go projects",
	Long:    `Rum is a code generation toolkit and http framework that helps you generate boilerplate code for templates, services, repositories, and more.`,
	Version: version,
}

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize a new rum.yaml configuration file",
	Long:  `Create a new rum.yaml configuration file with example settings.`,
	RunE:  runInit,
}

var (
	forceScaffold bool
)

var scaffoldCmd = &cobra.Command{
	Use:   "scaffold",
	Short: "Generate a complete project structure from templates",
	Long: `Generate a complete project structure based on the scaffold configuration in rum.yaml.

This command creates a new project with a predefined structure including:
- CLI commands
- HTTP server setup
- Configuration management
- Domain models
- Repository and service layers
- Middleware and controllers
- Database migrations

Example rum.yaml scaffold configuration:

  scaffold:
    enabled: true
    template_dir: "templates/project"
    output_dir: "../myapp"
    variables:
      Module: "github.com/user/myapp"
      AppName: "myapp"
      AppDescription: "My awesome application"
      DBUser: "postgres"
      DBPassword: "password"
      DBName: "mydb"
`,
	RunE: runScaffold,
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&cfgFile, "config", "c", "rum.yaml", "config file path")
	scaffoldCmd.Flags().BoolVarP(&forceScaffold, "force", "f", false, "overwrite existing files in output directory")
	rootCmd.AddCommand(initCmd)
	rootCmd.AddCommand(scaffoldCmd)
}

func runGenerate(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	generated := false

	// Generate templates if configured
	if cfg.HasTemplates() {
		fmt.Println("Generating templates...")
		gen := generator.NewTemplatesGenerator(cfg.Templates)
		if err := gen.Generate(); err != nil {
			return fmt.Errorf("generating templates: %w", err)
		}
		generated = true
	}

	// Future: Add other generators here
	// if cfg.HasServices() { ... }
	// if cfg.HasRepositories() { ... }

	if !generated {
		fmt.Println("No components configured in rum.yaml. Nothing to generate.")
		fmt.Println("Run 'rum init' to create a sample configuration.")
	}

	return nil
}

func runScaffold(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	if !cfg.HasScaffold() {
		return fmt.Errorf("scaffold configuration not found or disabled in %s", cfgFile)
	}

	// Override force flag from command line if provided
	if forceScaffold {
		cfg.Scaffold.Force = true
	}

	fmt.Printf("Scaffolding project to %s...\n", cfg.Scaffold.OutputDir)

	gen := generator.NewScaffoldGenerator(cfg.Scaffold)
	if err := gen.Generate(); err != nil {
		return fmt.Errorf("scaffolding project: %w", err)
	}

	fmt.Println("\n✓ Project scaffolded successfully!")
	fmt.Printf("\nNext steps:\n")
	fmt.Printf("  cd %s\n", cfg.Scaffold.OutputDir)
	fmt.Printf("  cd backend && go mod tidy\n")
	fmt.Printf("  cd backend && go run main.go serve\n")

	return nil
}

func runInit(cmd *cobra.Command, args []string) error {
	if _, err := os.Stat(cfgFile); err == nil {
		return fmt.Errorf("%s already exists", cfgFile)
	}

	sample := `# Rum configuration file
# Documentation: https://github.com/4Sigma/rum

# Template generation configuration
templates:
  # Root directory where templates_gen.go will be generated
  root: "."
  # Package name for generated code
  package: "main"
  # Template directories (glob patterns, supports **)
  dirs:
    - "templates/**/*.tmpl"

# Project scaffolding configuration
# Uncomment to enable project generation
# scaffold:
#   enabled: true
#   template_dir: "templates/project"
#   output_dir: "../myapp"
#   force: false  # Set to true to overwrite existing files
#   variables:
#     Module: "github.com/user/myapp"
#     AppName: "myapp"
#     AppDescription: "My awesome application"
#     AppLongDescription: "A comprehensive application built with Go"
#     DBUser: "postgres"
#     DBPassword: "password"
#     DBName: "mydb"
#     JWTSecret: "change-me-in-production"
#     License: "MIT"

# Future components (not yet implemented):
# services:
#   output_dir: "internal/services"
# repositories:
#   output_dir: "internal/repositories"
#   sqlc_config: "sqlc.yaml"
# graphql:
#   schema: "schema.graphql"
# openapi:
#   spec: "openapi.yaml"
`

	if err := os.WriteFile(cfgFile, []byte(sample), 0644); err != nil {
		return fmt.Errorf("writing config file: %w", err)
	}

	fmt.Printf("Created %s\n", cfgFile)
	fmt.Println("Edit the file to configure your project, then run 'rum gen'")
	return nil
}
