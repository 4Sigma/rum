package main

import (
	"fmt"
	"os"
	"path/filepath"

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
	Use:           "rum",
	Short:         "Rum - Code generation toolkit and http framework for Go projects",
	Long:          `Rum is a code generation toolkit and http framework that helps you generate boilerplate code for templates, services, repositories, and more.`,
	Version:       version,
	SilenceUsage:  true,
	SilenceErrors: true,
}

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Initialize a new rum.yaml configuration file",
	Long:  `Create a new rum.yaml configuration file with example settings.`,
	RunE:  runInit,
}

var scaffoldCmd = &cobra.Command{
	Use:   "scaffold",
	Short: "Generate a complete project structure from templates",
	Long: `Generate a project from the scaffold configuration in rum.yaml, or bring an
existing one up to date. It is safe to re-run from the project root.

Ownership is decided by file name:
- files ending in _gen.go are owned by rum: they carry a "DO NOT EDIT" header
  and are rewritten on every run (deleted when their feature is turned off);
- every other file is generated once and then belongs to you: rum never
  touches it again.

To add a feature later, edit rum.yaml in the project and run "rum scaffold"
again. New files appear; wiring them into your code is up to you, see
https://github.com/4Sigma/rum/blob/main/docs/enabling-features.md

A relative output_dir is resolved against the directory of the config file,
so output_dir: "." means "the project this rum.yaml lives in". Templates are
embedded in rum; template_dir (also relative to the config file) overrides
them for template development.

Example rum.yaml scaffold configuration:

  scaffold:
    enabled: true
    output_dir: "../myapp"
    features:
      graphql: true
      subscriptions: true   # needs graphql and session
      auth: [session, apikey]
    variables:
      Module: "github.com/user/myapp"
      AppName: "myapp"
      DBUser: "postgres"
      DBName: "mydb"
`,
	RunE: runScaffold,
}

var genCmd = &cobra.Command{
	Use:   "gen",
	Short: "Generate code",
}

var genEnumCmd = &cobra.Command{
	Use:   "enum <file.go>",
	Short: "Generate enum helpers for string types annotated with // ENUM(A, B)",
	Long: `Generate <file>_enum.go next to the given file, with parsing, text/JSON
marshalling and database/sql support for every string type annotated with
// ENUM(A, B). Meant for: //go:generate rum gen enum $GOFILE`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		_, err := generator.GenerateEnums(args[0])
		return err
	},
}

func init() {
	genCmd.AddCommand(genEnumCmd)
	rootCmd.AddCommand(genCmd)
	rootCmd.PersistentFlags().StringVarP(&cfgFile, "config", "c", "rum.yaml", "config file path")
	rootCmd.AddCommand(initCmd)
	rootCmd.AddCommand(scaffoldCmd)
}

func runScaffold(cmd *cobra.Command, args []string) error {
	cfg, err := config.Load(cfgFile)
	if err != nil {
		return fmt.Errorf("loading config: %w", err)
	}

	if !cfg.HasScaffold() {
		return fmt.Errorf("scaffold configuration not found or disabled in %s", cfgFile)
	}

	if err := cfg.Scaffold.Validate(); err != nil {
		return fmt.Errorf("invalid scaffold config: %w", err)
	}

	// Paths in rum.yaml are relative to the file, so that the copy scaffolded
	// into the project (output_dir: ".") works from wherever it is run.
	sc := cfg.Scaffold
	base := filepath.Dir(cfgFile)
	sc.OutputDir = resolveFrom(base, sc.OutputDir)
	if sc.TemplateDir != "" {
		sc.TemplateDir = resolveFrom(base, sc.TemplateDir)
	}

	res, err := generator.NewScaffoldGenerator(sc).Generate()
	if err != nil {
		return fmt.Errorf("scaffolding project: %w", err)
	}
	printResult(res, sc.OutputDir)
	return nil
}

func resolveFrom(base, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(base, path)
}

// enablingFeaturesDoc is where the per-feature wiring edits are documented.
const enablingFeaturesDoc = "https://github.com/4Sigma/rum/blob/main/docs/enabling-features.md"

func printResult(res *generator.Result, dir string) {
	for _, group := range []struct {
		label string
		files []string
	}{{"created", res.Created}, {"updated", res.Updated}, {"deleted", res.Deleted}} {
		for _, f := range group.files {
			fmt.Printf("%-8s %s\n", group.label, f)
		}
	}
	fmt.Printf("%d created, %d updated, %d deleted, %d unchanged (%s)\n",
		len(res.Created), len(res.Updated), len(res.Deleted), res.Unchanged, dir)

	switch {
	case res.ProjectExisted && len(res.Created) > 0:
		fmt.Printf("\nNew files were added to an existing project. Your own code does not use them yet.\nThe edits to wire a feature in (server.go, serve.go, ...) are listed per feature in:\n  %s\nthen run go mod tidy -e, go generate and go mod tidy in backend/.\n", enablingFeaturesDoc)
	case !res.ProjectExisted:
		fmt.Printf("\nNext steps:\n  cd %s/backend && go mod tidy -e && go generate ./... && go mod tidy\n  go run . migrate up && go run . serve\n", dir)
	}
	if len(res.Deleted) > 0 {
		fmt.Printf("\nRum-owned files of disabled features were deleted: remove any references to them from your own code.\n")
	}
}

func runInit(cmd *cobra.Command, args []string) error {
	if _, err := os.Stat(cfgFile); err == nil {
		return fmt.Errorf("%s already exists", cfgFile)
	}

	sample := `# Rum configuration file — https://github.com/4Sigma/rum
# Run 'rum scaffold' to generate the project. The project gets its own rum.yaml:
# edit that one and re-run 'rum scaffold' inside the project to add features.
scaffold:
  enabled: true
  output_dir: "../myapp"   # relative to this file
  backend:
    GoVersion: "1.27"
    AlpineVersion: "3.24"
  docker_compose:
    PostgreSQLVersion: "17"
  features:
    graphql: true
    subscriptions: true     # needs graphql and session
    auth: [session, apikey]
  variables:
    Module: "github.com/user/myapp"
    AppName: "myapp"
    AppDescription: "My awesome application"
    AppLongDescription: ""
    License: "MIT"
    DBUser: "myapp"
    DBName: "myapp"
`

	if err := os.WriteFile(cfgFile, []byte(sample), 0644); err != nil {
		return fmt.Errorf("writing config file: %w", err)
	}

	fmt.Printf("Created %s\n", cfgFile)
	fmt.Println("Edit the file to configure your project, then run 'rum scaffold'")
	return nil
}
