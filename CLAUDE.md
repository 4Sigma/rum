# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

Rum (`github.com/4Sigma/rum`) is two things in one Go module:

1. A **code-generation CLI** (`cmd/rum`) — scaffolds new Go projects and generates a type-safe template manager.
2. A **runtime library** — reusable packages (`http`, `template_manager`) that scaffolded projects import.

Status: early development. The README and `templates/project/README_TEMPLATES.md` describe a richer generated structure than the templates that currently exist on disk — treat README_TEMPLATES as intent, the `templates/project/` tree as ground truth.

## North Star — small modules yes, control flow no

Rum is an **ecosystem of small, independent Go modules** (`github.com/rum-go-framework/<name>`, one repo + `go.mod` each) plus this **scaffold CLI** that generates a project wired to them. Design: `docs/superpowers/specs/2026-11-14-rum-ecosystem-design.md`.

- **Modules** hold the code whose fixes must reach every project with a dependency bump (authn, session, apikey, password, authz, mail, storage, ...). Stdlib-first, minimal deps; heavy SDK backends live in submodules with their own `go.mod`.
- **Generated code** comes in two kinds, decided by file name:
  - `*_gen.go` — `DO NOT EDIT`, rum-owned infrastructure (GraphQL handler, session login/logout/me, trusted-proxy middleware, migrate/test-email commands, infra config sections). Rewritten on every `rum scaffold`, deleted when its feature is disabled. Plain functions with explicit deps — never methods on user types, never calling into user code.
  - Everything else — generated **once**, then the user's (router/server.go, main, cmd root/serve, app config, AuthContext, policies, users schema/migrations/sqlc/store, resolvers). rum never touches it again.
  The user's router *mounts* the generated handlers: control flow stays in user code. The project keeps its `rum.yaml`; adding a feature = edit it and re-run `rum scaffold` (idempotent; a newly enabled handler must be mounted by hand).

Small interfaces the app implements (like `scs.Store`, `session.CredentialStore`) are fine. **Rum must still never become a framework.** When asked to implement a feature, judge whether it crosses that line; if it does, stop and warn the user before implementing, and help redesign it. Be critical, not agreeable.

Smells (warn on these):
- A module that owns the control flow: mounts routes, base controllers to embed, lifecycle/bootstrap layer, DI container, custom router, ORM, plugin system.
- A module that owns the app's domain or schema (e.g. a `users` table). "Don't rebuild Django."
- One big module dragging heavy deps into users who need only one piece.
- "Magic": reflection, registration side-effects, conventions invisible in the user's code.
- Config knobs that drive runtime behavior inside the CLI instead of filling a template once.

Principles:
- **Codegen for structure, modules for shared logic.** Wiring is generated; security-sensitive or repeated logic is a module.
- **Stdlib-first.** `net/http`, `log/slog` (modules take `*slog.Logger`), `http.CrossOriginProtection` for CSRF. Chosen libs: chi v5, gqlgen, pgx v5 + sqlc, scs (Redis store), cobra + viper.
- **Templates own structure; the tool only fills blanks.**

Reference for "what good generated code looks like": `/home/agreco/Develop/4sigma/endomax-cloud/backend` (work topic-by-topic, don't read the whole project).

## Commands

```bash
go build -v ./...        # build everything (CI: .github/workflows/go.yml)
go test -v ./...         # run all tests
go test -v ./internal/generator                       # one package
go test -v -run TestName ./internal/config            # one test

go run ./cmd/rum init                  # write a sample rum.yaml
go run ./cmd/rum scaffold              # generate a project from rum.yaml
go run ./cmd/rum scaffold              # also: re-run inside a generated project to regenerate in place
go run ./cmd/rum scaffold -c path/to/rum.yaml
```

Module workspace + release tooling (`just release/bump/outdated/push_all`): `workspace/README.md`; `~/Develop/rum-go-framework/justfile` is a symlink to `workspace/justfile`.

There is no lint step in CI beyond `go build`/`go test` (plus CodeQL + dependency-review workflows).

`rum gen enum <file.go>` (usable as `//go:generate rum gen enum $GOFILE`) turns `// ENUM(A, B)` string types into a zero-dependency `<file>_enum.go`, a drop-in for the go-enum subset endomax uses (`internal/generator/enum.go`). The template-manager generator (`internal/generator/templates.go`, `TemplatesGenerator`) exists and is tested but is **not yet wired to a CLI command**.

## Architecture

Everything is driven by **`rum.yaml`** (parsed in `internal/config/config.go`). Two independent feature blocks:

- `templates:` → `TemplatesConfig` → `internal/generator/templates.go`
- `scaffold:`  → `ScaffoldConfig`  → `internal/generator/scaffold.go`

`HasTemplates()` / `HasScaffold()` gate whether each runs. Example configs live in `examples/scaffold/`.

### Scaffold flow (`ScaffoldGenerator`)
Walks the templates embedded from `templates/project/` (`templates/embed.go`; `template_dir` is an optional on-disk override for template development), processes every `*.tmpl` file through Go's `text/template`, strips the `.tmpl` suffix, and writes to `output_dir` (relative paths resolve against the config file's dir). Template data comes from `buildTemplateData()`, which layers: hardcoded version defaults (Go 1.27 / Alpine 3.24 / Postgres 17) ← `scaffold.variables` map ← `scaffold.backend` / `scaffold.docker_compose` overrides. Ownership is by file name: `*_gen.go` get the DO NOT EDIT header, are rewritten when content changes and deleted when they render empty; every other file is written only if missing. Re-runs are idempotent; `Generate()` returns a `Result` (created/updated/deleted/unchanged) the CLI prints. The project gets its own `rum.yaml` (`templates/project/rum.yaml.tmpl`, no secrets).

### Template-generator flow (`TemplatesGenerator`)
Scans glob dirs (supports recursive `**` via `splitRecursivePattern`), derives a PascalCase const name per template via `pathToPascalCase` (path-prefixed, e.g. `openapi/api.tmpl` → `OpenapiApi`), checks for duplicate const names and validates template syntax, then emits `templates_gen.go` (`outputTemplate` in `templates.go`). That generated file `//go:embed`s the templates and wires up a `rumtpl.Manager`.

### Runtime template manager (`template_manager/`, package `rumtpl`)
`Manager` wraps `html/template`, registering each template under its **full relative path** as the lookup name. `Render(Name, data)` looks up by that path and executes. `Name` is the type the generated consts use. This is what generated `templates_gen.go` files depend on.

### Runtime library packages
- `http/helper.go` — `DecodeJSONBody` (strict JSON: rejects unknown fields, enforces 200MB cap, returns `*MalformedRequest` with an HTTP status) and `JSONResponse` (uniform `Response` envelope: `status`/`code`/`message`/`data`).

Moved out to `github.com/rum-go-framework/*`: password hashing (`password`), sessions (`session`), OTel bootstrap (`otel`), openssl-compatible stream cipher (`blockcipher`).

## Module path gotcha

The import path is `github.com/4Sigma/rum` (capital S). Match it exactly in new imports; it differs from the lowercase module paths used in example scaffold configs (`github.com/4sigma/...`).
