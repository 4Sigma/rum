# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

Rum (`github.com/4Sigma/rum`) is two things in one Go module:

1. A **code-generation CLI** (`cmd/rum`) — scaffolds new Go projects and generates a type-safe template manager.
2. A **runtime library** — reusable packages (`http`, `otel`, `crypto`, `template_manager`) that scaffolded projects import.

Status: early development. The README and `templates/project/README_TEMPLATES.md` describe a richer generated structure than the templates that currently exist on disk — treat README_TEMPLATES as intent, the `templates/project/` tree as ground truth.

## North Star — Rum is NOT a framework

**Rum is a scaffolding / code-generation tool. It must never become a mini-framework.** The product generates plain, idiomatic Go that the user *owns* and edits freely. It does not impose a runtime the generated app must obey.

This is a hard design constraint, not a preference. When asked to implement a feature, **actively judge whether it pushes Rum toward becoming a framework. If it does, stop and warn the user before implementing**, then help redesign it the scaffold way. Be critical of proposed features — the goal is to help design the *product* correctly, not to say yes.

Smells that mean "this is turning into a framework" (warn on these):
- A required runtime package the generated app *must* import to function (vs. optional, deletable helpers).
- Base types / interfaces / abstract controllers the user is forced to implement or embed.
- A custom router, DI container, ORM, lifecycle/bootstrap layer, or plugin system.
- Config knobs that exist to drive runtime behavior rather than to fill a template once.
- Generated code that calls back into Rum at runtime instead of standing alone.
- "Magic" — reflection, registration side-effects, conventions the user can't see in their own code.

Principles that keep it a scaffold:
- **Codegen over abstraction.** Emit concrete code, not a layer that hides it.
- **Generated code is forkable and deletable.** After scaffolding, the user's project should compile and run with zero `github.com/4Sigma/rum` runtime dependency, or with only optional, easily-removed helpers.
- **Stdlib-first.** Prefer `net/http`, `database/sql`, `log/slog` shapes the user already knows.
- **Templates own structure; the tool only fills blanks.** No behavior smuggled into the binary.
- **Runtime packages (`http`, `otel`, `crypto`) stay small, optional, and copy-paste-able** — convenience, never a contract.

Reference for "what good generated code looks like": `/home/agreco/Develop/4sigma/endomax-cloud/backend` (work topic-by-topic, don't read the whole project).

## Commands

```bash
go build -v ./...        # build everything (CI: .github/workflows/go.yml)
go test -v ./...         # run all tests
go test -v ./internal/generator                       # one package
go test -v -run TestName ./internal/config            # one test

go run ./cmd/rum init                  # write a sample rum.yaml
go run ./cmd/rum scaffold              # generate a project from rum.yaml
go run ./cmd/rum scaffold --force      # overwrite non-empty output dir
go run ./cmd/rum scaffold -c path/to/rum.yaml
```

There is no lint step in CI beyond `go build`/`go test` (plus CodeQL + dependency-review workflows).

Note: `rum init`'s output text mentions a `rum gen` command, but only `init` and `scaffold` are registered in `cmd/rum/main.go`. The template-manager generator (`internal/generator/templates.go`, `TemplatesGenerator`) exists and is tested but is **not yet wired to a CLI command**.

## Architecture

Everything is driven by **`rum.yaml`** (parsed in `internal/config/config.go`). Two independent feature blocks:

- `templates:` → `TemplatesConfig` → `internal/generator/templates.go`
- `scaffold:`  → `ScaffoldConfig`  → `internal/generator/scaffold.go`

`HasTemplates()` / `HasScaffold()` gate whether each runs. Example configs live in `examples/scaffold/`.

### Scaffold flow (`ScaffoldGenerator`)
Walks `template_dir` (`templates/project/`), processes every `*.tmpl` file through Go's `text/template`, strips the `.tmpl` suffix, and writes to `output_dir`. Template data comes from `buildTemplateData()`, which layers: hardcoded version defaults (Go 1.25 / Alpine 3.22 / Postgres 17) ← `scaffold.variables` map ← `scaffold.backend` / `scaffold.docker_compose` overrides. Refuses a non-empty `output_dir` unless `force`. **One-time files** (e.g. `backend/sqlc.yaml`, `backend/.env`) are skipped if they already exist so re-scaffolding doesn't clobber generated SQL/secrets — see `oneTimeFiles` map in `scaffold.go` plus `one_time_files` in config.

### Template-generator flow (`TemplatesGenerator`)
Scans glob dirs (supports recursive `**` via `splitRecursivePattern`), derives a PascalCase const name per template via `pathToPascalCase` (path-prefixed, e.g. `openapi/api.tmpl` → `OpenapiApi`), checks for duplicate const names and validates template syntax, then emits `templates_gen.go` (`outputTemplate` in `templates.go`). That generated file `//go:embed`s the templates and wires up a `rumtpl.Manager`.

### Runtime template manager (`template_manager/`, package `rumtpl`)
`Manager` wraps `html/template`, registering each template under its **full relative path** as the lookup name. `Render(Name, data)` looks up by that path and executes. `Name` is the type the generated consts use. This is what generated `templates_gen.go` files depend on.

### Runtime library packages
- `http/helper.go` — `DecodeJSONBody` (strict JSON: rejects unknown fields, enforces 200MB cap, returns `*MalformedRequest` with an HTTP status) and `JSONResponse` (uniform `Response` envelope: `status`/`code`/`message`/`data`).
- `otel/otel.go` — `SetupOTelSDK` bootstraps OTLP/gRPC traces+metrics+logs; requires `OTEL_EXPORTER_OTLP_ENDPOINT`; returns a `shutdown` func that must be called.
- `crypto/phc/` — Argon2 password hashing in PHC string format. `crypto/block_cipher/` — symmetric block cipher helpers.

## Module path gotcha

The import path is `github.com/4Sigma/rum` (capital S). Match it exactly in new imports; it differs from the lowercase module paths used in example scaffold configs (`github.com/4sigma/...`).
