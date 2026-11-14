// Package templates embeds the project scaffold templates into the rum binary.
package templates

import "embed"

// FS holds the scaffold templates under project/. "all:" keeps dotfiles such
// as .env.tmpl and .gitignore.tmpl.
//
//go:embed all:project
var FS embed.FS
