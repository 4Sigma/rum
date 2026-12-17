# Enabling a feature after the project was scaffolded

Every step below was run on a real project: scaffold without the feature,
commit, enable it, re-run `rum scaffold`, make exactly these edits. The result
has the same routes and middleware as a project scaffolded with the feature
from the start, and `go build ./... && go vet ./...` pass.

Why edits are needed: `rum scaffold` writes the new `*_gen.go` files and the
new one-time files (store adapters, migrations, `auth.go`, `graph/`, ...), but
never touches one-time files that already exist: `server.go`, `serve.go`,
`root.go`, `go.mod`, ... (`rum scaffold --diff` lists how they differ from the
current templates). Dev infrastructure (`docker-compose.yml`, `Dockerfile.dev`,
`Dockerfile.migrate`, `.air.toml`) is rum-owned and updated for you. The router mounts the generated handlers,
so the wiring is yours.

## Procedure

1. Edit `rum.yaml` in the project root (`graphql`, `subscriptions`, `auth`;
   `subscriptions` needs `graphql` and `session`).
2. `rum scaffold` from the project root. Read the `created` list.
   If a migration number is already in use, rum reports the file as `skipped`.
   Use `rum scaffold --diff` to see the template and write the migration at the next free number.
3. Apply the edits for your feature below (paths relative to `backend/`).
4. `go mod tidy -e && go generate ./... && go mod tidy && go build ./... && go vet ./...`
   (`go.mod` needs no manual edit: tidy adds the new modules).
5. Run `docker compose run --rm --build migrate` if the feature added migrations.

To enable several features, apply the sections in this order: GraphQL,
authentication (session and/or API keys), subscriptions.

## GraphQL

`graphql: true`. One file, `internal/apps/web/server.go`:

```go
import "<module>/graph"

func (s *Server) mountPublicRoutes(r chi.Router) {
	r.Handle("/playground", NewGraphQLPlayground("<app> GraphQL", "/api/graphql"))
	s.mountGraphQLRoutes(r)
}

func (s *Server) mountGraphQLRoutes(r chi.Router) {
	schema := graph.NewExecutableSchema(graph.Config{
		Resolvers: graph.NewResolver(s.logger),
	})
	h := NewGraphQLHandler(schema, s.logger, s.cfg.HTTP.AllowedOrigins)
	r.Handle("/graphql", h)
}
```

Enabled after authentication already exists? Call `s.mountGraphQLRoutes(r)`
from `mountAuthenticatedRoutes` instead (after `r.Get("/me", s.me)`), keep only
the playground in `mountPublicRoutes`, and use
`graph.NewResolver(s.logger, s.authz)` (see Authentication, step 5).

## Authentication

`auth: [session]` and/or `auth: [apikey]` for a project without
authentication. rum creates `internal/auth`, `internal/authzpolicy`,
`cmd/user.go`, the users migration and sqlc queries, the store adapter,
and (session) `web/auth_gen.go`.

### Both methods

1. `cmd/root.go`: register the `user` command.

   ```go
   newTestEmailCmd(...),
   newUserCmd(),
   ```

2. `internal/apps/web/server.go`: add the store and policy engine.

   ```go
   import (
   	"<module>/internal/auth"
   	"<module>/internal/authzpolicy"
   	"<module>/internal/repository/postgresql"
   )

   type Server struct {
   	// ...existing fields
   	store *postgresql.Store
   	authz *authzpolicy.Engine
   }

   // in NewHandler, before `return s.router()`
   s.store = postgresql.NewStore(d.DB)
   s.authz = authzpolicy.NewEngine(d.Logger)
   ```

3. Same file: the authenticated route group, inside `r.Route("/api", ...)`
   after `r.Group(s.mountPublicRoutes)`:

   ```go
   r.Group(s.mountAuthenticatedRoutes)
   ```

   and at the end of the file:

   ```go
   func (s *Server) mountAuthenticatedRoutes(r chi.Router) {
   	r.Use(auth.Middleware(s.authOptions()))
   	r.Get("/me", s.me)
   }

   func (s *Server) me(w http.ResponseWriter, r *http.Request) {
   	ac, _ := auth.From(r.Context())
   	httpx.JSONResponse(w, "ok", ac)
   }
   ```

4. `authOptions` (same file) lists what the enabled methods need, see the
   session and API key parts below.

5. GraphQL already enabled: move `s.mountGraphQLRoutes(r)` from
   `mountPublicRoutes` into `mountAuthenticatedRoutes`, otherwise the API stays
   public. In `graph/resolver.go` add `authz *authzpolicy.Engine` to
   `Resolver`, make it `NewResolver(logger *slog.Logger, authz *authzpolicy.Engine)`
   and call `graph.NewResolver(s.logger, s.authz)`.

### Session (needs Redis)

- `docker-compose.yml` needs no edit: it is rum-owned, so `rum scaffold` already added the `redis` service. Without Docker, the default `localhost:6379` is used.
- `cmd/serve.go`: create the client and pass it in.

  ```go
  import "github.com/redis/go-redis/v9"

  rdb := redis.NewClient(&redis.Options{
  	Addr:     cfg.Redis.Address,
  	Password: cfg.Redis.Password,
  	DB:       cfg.Redis.DB,
  })
  defer rdb.Close()

  handler, err := web.NewHandler(web.Deps{
  	// ...
  	Redis: rdb,
  	Mail:  newMailer(cfg.Mail),
  })
  ```

- `internal/config/config.go`: the password links need the public URL of the
  frontend. Add `PublicURL string \`mapstructure:"public_url"\`` to `AppConfig`,
  `v.SetDefault("app.public_url", "")` in `Load`, an `AppConfig.Validate` that
  requires an http(s) URL and call it from `Config.Validate`; set
  `<PREFIX>_APP_PUBLIC_URL` in `.env`. `rum scaffold --diff` shows all of it.

- `server.go`:

  ```go
  import (
  	"github.com/alexedwards/scs/goredisstore"
  	"github.com/alexedwards/scs/v2"
  	"github.com/redis/go-redis/v9"
  	"github.com/rum-go-framework/session"
  )

  type Deps struct { /* ... */ Redis *redis.Client }
  type Server struct { /* ... */ sessions *scs.SessionManager }

  // NewHandler, next to s.store
  s.sessions = session.NewSessionManager(goredisstore.New(d.Redis))
  s.links = session.NewLinks(goredisstore.NewWithPrefix(d.Redis, "pwlink:"))
  s.mail = d.Mail

  // router(): first line inside r.Route("/api", ...)
  r.Use(s.sessions.LoadAndSave)

  // mountPublicRoutes
  sessionAuth := SessionAuth{Sessions: s.sessions, Store: s.store, Logger: s.logger}
  loginLimiter := httpx.NewRateLimiter(10, time.Minute)
  r.With(loginLimiter.Middleware(nil)).Post("/auth/login", sessionAuth.Login)
  r.Post("/auth/logout", sessionAuth.Logout)
  // plus the password reset routes, see below

  // authOptions
  return auth.Options{Sessions: s.sessions, Users: s.store}
  ```

- Password reset (`PasswordReset` in `web/auth_gen.go`). Add `Mail mail.Sender` to
  `Deps`, `links *session.Links` and `mail mail.Sender` to `Server`, then take
  `passwordReset` and its two routes, `sendPasswordLink` and `checkPassword`
  from a fresh scaffold (`rum scaffold --diff` lists `server.go`).
- `internal/auth/auth.go`: `Options` gets `Users` (an interface with
  `PasswordHash`), and `buildAuthContext(o Options)` returns the function that
  loads the user and refuses a session for which `session.MatchesPassword`
  is false. `recheck.go` calls `buildAuthContext(o)` the same way.
- The store: `GetPasswordHash` and `ChangePassword` in `sqlc/sql/users.sql`, and
  `PasswordHash` and `ChangePassword` in `store_session.go`.
- `go.mod`: `session` v0.2.0 or later. `session.Login` and `CheckCredentials`
  changed: sessions opened before the upgrade end once.

### API keys

`authOptions` in `server.go`:

```go
return auth.Options{
	APIKeys:      s.store,
	APIKeyPrefix: s.cfg.APIKey.Prefix,
}
```

Nothing else: the `apikey` command (`user apikey`) is already registered by
`newUserCmd`, and the migration and `store_apikey.go` are new files.

## Adding API keys to a project that has sessions

`auth: [session, apikey]`. rum creates `cmd/user_apikey.go`,
`repository/postgresql/store_apikey.go`, the api_keys migration and queries,
and updates `config_gen.go` (`cfg.APIKey`). Three edits:

1. `server.go`, `authOptions`: add `APIKeys: s.store` and
   `APIKeyPrefix: s.cfg.APIKey.Prefix` next to `Sessions`.
2. `internal/auth/auth.go`:

   ```go
   import "github.com/rum-go-framework/apikey"

   type Options struct {
   	Sessions     *scs.SessionManager
   	APIKeys      apikey.Store
   	APIKeyPrefix string
   }

   // authenticator: add to authn.AnyOf(...)
   apikey.NewAuthenticator(o.APIKeyPrefix, o.APIKeys),

   // buildAuthContext: add before default
   case apikey.Method:
   	// TODO: load the key owner by s.ID and apply the limits of an API key.
   	return AuthContext{UserID: s.ID, Method: s.Method}, nil
   ```

3. `cmd/user.go`, in `newUserCmd`: `userCmd.AddCommand(newUserAPIKeyCmd())`.

Run `docker compose run --rm --build migrate` afterwards.

## Subscriptions

`graphql: true`, `subscriptions: true`, `auth: [session]` (at least). rum
rewrites `web/graphql_gen.go` (WebSocket transport) and
`graph/errors_gen.go`. Apply GraphQL and session first, then in `server.go`,
`mountGraphQLRoutes`, before `r.Handle("/graphql", h)`:

```go
// Authentication runs at the WebSocket handshake only: keep checking it
// while subscriptions are open. (Queries and mutations are refused over
// WebSocket: they go over HTTP, which authenticates every request.)
h = EndWebSocketOnAuthLoss(h, DefaultWebSocketRecheckInterval, auth.Recheck(s.authOptions()), s.logger)
```

`auth.Recheck` comes with the new one-time file `internal/auth/recheck.go`.
The `Subscription` type and the `pings` example resolver in a fresh
scaffold are demo code: add your own subscriptions to `graph/schema.graphqls`.

## Upgrading a project generated with goose

1. In `backend/internal/repository/postgresql/migration/`, rename each existing
   migration from `00001_name.sql` to `001_name.sql` and so on, preserving
   its migration number and your SQL. Remove each `-- +goose Up` marker and
   replace each `-- +goose Down` marker with a blank line followed by
   `---- create above / drop below ----`. Convert any other directives for
   tern as needed. If tern reads an unconverted goose file, it will run the
   Down SQL as part of the up migration. Convert the files before scaffolding
   so rum sees the renamed files and leaves them in place.
2. Remove the `newMigrateCmd` line from `backend/cmd/root.go` and delete
   `backend/internal/repository/postgresql/migration/migration.go`.
   Drop the goose requirement from `backend/go.mod` and run `go mod tidy`
   after the next step.
3. Run `rum scaffold` from the project root. It deletes `backend/cmd/migrate_gen.go`,
   updates the Compose configuration, and writes `tern.conf` in the migration
   directory if it is missing. Check that each migration number appears once,
   especially if you customized any of the original filenames.
4. Before running the `migrate` service, initialize tern's `schema_version`
   table in each existing database to the number of already-applied migrations.
   Verify that they form a contiguous sequence starting at 1 and that the database
   schema matches that version. Start with a fresh database if you can discard
   the existing data.
