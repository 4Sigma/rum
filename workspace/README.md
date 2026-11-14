# Workspace and releases

How to work on rum and the `rum-go-framework` modules together, and how to release them.

## Layout

```
~/Develop/
├── rum/                       # this repo: CLI, templates, workspace tooling
└── rum-go-framework/          # not a repo: one git repo per module
    ├── go.work                # copy of rum/workspace/go.work.example
    ├── justfile -> ../rum/workspace/justfile
    ├── authn/  session/  apikey/  password/  authz/  httpx/  db/
    ├── mail/ (+ sendgrid/)  storage/ (+ s3/)  pubsub/ (+ redis/)
    └── pdf/  otel/  blockcipher/
```

Setup:

```bash
mkdir -p ~/Develop/rum-go-framework && cd ~/Develop/rum-go-framework
for m in apikey authn authz blockcipher db httpx mail otel password pdf pubsub session storage; do
  git clone https://github.com/rum-go-framework/$m.git
done
cp ../rum/workspace/go.work.example go.work
ln -s ../rum/workspace/justfile justfile
```

`go.work` makes every module resolve to its local checkout, so you can change two modules together without tagging. Each module's own `go.mod` still pins published versions, and CI and users only ever see those. Test a module alone with `GOWORK=off go test ./...`.

## Recipes (`just`, from `rum-go-framework/`)

| Recipe | What it does |
|---|---|
| `just status` | Branch, unpushed commits, dirty files and latest tag for every repo |
| `just push` | Push every module repo with unpushed commits. Sets the upstream on a repo's first push |
| `just push_all` | Same as `push`, plus the `rum` repo |
| `just tag <module> <vX.Y.Z>` | Tag and push. Refuses if the repo is dirty or has unpushed commits |
| `just bump <module> <vX.Y.Z>` | Point every dependent at the new version, build, test and commit locally |
| `just release <module> <vX.Y.Z>` | `tag` followed by `bump` |
| `just outdated` | List pins that differ from the latest tag |

### Submodules

A submodule lives in its parent's repo and is tagged with its directory as a prefix, as Go requires:

| Module | Tag |
|---|---|
| `mail/sendgrid` | `sendgrid/vX.Y.Z` in repo `mail` |
| `storage/s3` | `s3/vX.Y.Z` in repo `storage` |
| `pubsub/redis` | `redis/vX.Y.Z` in repo `pubsub` |

Always pass the module path (`just tag mail/sendgrid v0.2.0`). The recipes build the tag name.

## Releasing a module

```bash
# 1. commit the change in the module repo, then
just push_all
just release authn v0.1.1
just push_all        # pushes the bump commits made by `release`
```

`release` tags the module and then runs `bump`. `bump` finds every dependent:

- module `go.mod` files that require the module; for each one it runs `go get module@version`, `go mod tidy`, `go build`, `go test` and makes a local commit `deps: bump authn to v0.1.1`;
- `rum/templates/project/backend/go.mod.tmpl`; it rewrites the pin, runs the generator tests and commits.

`bump` stops at the first failure and pushes nothing. It fetches straight from GitHub (`GOPROXY=direct`, `GONOSUMDB=github.com/rum-go-framework`), because the public proxy and sumdb can lag behind a tag pushed seconds ago.

Dependents are not re-released automatically. Go's minimal version selection already gives users the highest version anyone requires. If `session v0.1.0` requires `authn v0.1.0` and the app's go.mod (from the template) requires `authn v0.1.1`, the app builds with v0.1.1. Tag a dependent only when its own users must get the new minimum.

### Template pins ahead of tags

When a template fix needs an unreleased module change, bump the pin in `go.mod.tmpl` together with the template change. Then tag the module before anyone scaffolds. `just outdated` shows such a pin as `vNEW -> vOLD`.

### Go version

The modules target Go 1.25 (`go.work` uses `go 1.25.4`). Bumping a third-party dependency can silently raise the `go` directive, as newer otel and x/net need 1.26. Pin those dependencies, or raise the directive in every module and in `go.work` together.

## Releasing rum

rum is installed with `go install …/cmd/rum@<version>`. The templates are embedded, so a rum version fully determines what `rum scaffold` generates. Tag it like any module, from the `rum` repo:

```bash
git tag v0.X.Y && git push origin v0.X.Y
```
