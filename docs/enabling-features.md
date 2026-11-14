# Enabling a feature after the project was scaffolded

Every step below was run on a real project: scaffold without the feature,
commit, enable it, re-run `rum scaffold`, make exactly these edits. The result
has the same routes and middleware as a project scaffolded with the feature
from the start, and `go build ./... && go vet ./...` pass.

Why edits are needed: `rum scaffold` writes the new `*_gen.go` files and the
new one-time files (store adapters, migrations, `auth.go`, `graph/`, ...), but
never touches files that already exist: `server.go`, `serve.go`, `root.go`,
`go.mod`, `docker-compose.yml`, ... The router mounts the generated handlers,
so the wiring is yours.

## Procedure

1. Edit `rum.yaml` in the project root (`graphql`, `subscriptions`, `auth`;
   `subscriptions` needs `graphql` and `session`).
2. `rum scaffold` from the project root. Read the `created` list.
3. Apply the edits for your feature below (paths relative to `backend/`).
4. `go mod tidy -e && go generate ./... && go mod tidy && go build ./... && go vet ./...`
   (`go.mod` needs no manual edit: tidy adds the new modules).
5. `go run . migrate up` if the feature created migrations.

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

- `docker-compose.yml`: add the `redis` service and volume, make `backend`
  depend on it and give it the container address. Copy them from a fresh
  scaffold or from here:

  ```yaml
  # backend:
  depends_on:
    redis:
      condition: service_started
  environment:
    - APP_REDIS_ADDRESS=redis:6379     # <ENV_PREFIX>_REDIS_ADDRESS

  # services:
  redis:
    image: "redis:alpine"
    container_name: "<app>-redis"
    volumes:
      - redis-data:/data
    networks:
      - <app>
    ports:
      - 6379:6379

  # volumes:
  redis-data:
    driver: local
  ```

  Without Docker, the default `localhost:6379` is used.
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
  })
  ```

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

  // router(): first line inside r.Route("/api", ...)
  r.Use(s.sessions.LoadAndSave)

  // mountPublicRoutes
  sessionAuth := SessionAuth{Sessions: s.sessions, Store: s.store, Logger: s.logger}
  loginLimiter := httpx.NewRateLimiter(10, time.Minute)
  r.With(loginLimiter.Middleware(nil)).Post("/auth/login", sessionAuth.Login)
  r.Post("/auth/logout", sessionAuth.Logout)

  // authOptions
  return auth.Options{Sessions: s.sessions}
  ```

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

Run `go run . migrate up` afterwards.

## Subscriptions

`graphql: true`, `subscriptions: true`, `auth: [session]` (at least). rum
rewrites `web/graphql_gen.go` (WebSocket transport) and
`graph/errors_gen.go`. Apply GraphQL and session first, then in `server.go`,
`mountGraphQLRoutes`, before `r.Handle("/graphql", h)`:

```go
// Authentication runs at the WebSocket handshake only: keep checking it
// while subscriptions are open.
h = EndWebSocketOnAuthLoss(h, DefaultWebSocketRecheckInterval, auth.Recheck(s.authOptions()), s.logger)
```

`auth.Recheck` comes with the new one-time file `internal/auth/recheck.go`.
The `Subscription` type and the `pings` example resolver in a fresh
scaffold are demo code: add your own subscriptions to `graph/schema.graphqls`.
