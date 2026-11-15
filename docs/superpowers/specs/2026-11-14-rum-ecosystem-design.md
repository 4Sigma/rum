# Rum — ecosistema di moduli + scaffold

Data: 2026-11-14 · Stato: approvato

## Intento

Ho diversi progetti Go con la stessa base: autenticazione, autorizzazione, struttura delle cartelle, router, GraphQL con le subscription. Oggi la riscrivo ogni volta, e ogni progetto finisce un po' diverso.

Rum deve dare:
1. **Moduli piccoli e importabili**, ognuno con una sola responsabilità. Una correzione (per esempio una vulnerabilità) si fa una volta nel modulo e arriva a tutti i progetti con un aggiornamento della dipendenza.
2. **Uno scaffold** (`rum`) che genera il progetto e collega i moduli tra loro. Il codice generato è dell'utente.

In ogni progetto voglio scrivere solo ciò che è davvero specifico: le policy di autorizzazione, come si costruisce l'AuthContext, lo schema utenti (che cambia sempre un po') e la logica di dominio.

## Obiettivi
- Moduli indipendenti, ciascuno con repo, `go.mod` e versioni proprie, installabili da soli.
- Autenticazione modulare dietro una sola interfaccia: oggi sessione con cookie e chiavi API, domani OIDC senza cambiare l'interfaccia.
- Autorizzazione tramite `authz` (l'attuale `4Sigma/authz`).
- Scaffold con flag in `rum.yaml` (graphql, subscription, openapi, metodi di autenticazione) che genera un `server.go` concreto.

## Requisiti trasversali
- **Il meno possibile di librerie esterne**, nei moduli e nel codice generato. Si usa una libreria solo dove riscriverla non ha senso. Già scelte: chi v5 come router, gqlgen, il transport WebSocket di gqlgen (i WebSocket non si reimplementano), pgx v5 + sqlc, scs, cobra + viper per la CLI generata.
- **CSRF senza librerie:** si usa `http.CrossOriginProtection` della libreria standard (Go ≥ 1.25), che si basa sugli header `Sec-Fetch-Site`/`Origin`. Niente `gorilla/csrf` e niente endpoint `/api/csrf`.
- **Log** (*scelta mia*): i moduli accettano `*slog.Logger` (libreria standard). Il codice generato usa zerolog, come tutti i progetti esistenti, collegato ai moduli tramite il ponte `slog-zerolog`.

## Non-obiettivi (per ora)
- OIDC: va solo previsto nel design, non implementato.
- Frontend: è un altro capitolo, se ne parla in un design separato.
- Upload, TOTP, inviti, conferma email: emergono dai progetti, ma restano fuori dalla prima iterazione. Vanno annotati come estensioni future del modulo `session`/auth.
- Un comando `rum add <feature>`: superato. Il progetto conserva il suo `rum.yaml`; per aggiungere una feature si modifica e si rilancia `rum scaffold`, che è idempotente (vedi "Proprietà dei file generati").
- Modulo JWT separato: la validazione dei token Bearer arriverà con `oidc`.

## Anti-obiettivi (se succede, abbiamo fallito anche se funziona)
- **Rifare Django.** Nessun modulo possiede lo schema utenti o il modello di dominio.
- **Inversione del controllo.** Nessun modulo monta rotte al posto dell'app, impone controller base, cicli di vita, DI o router propri. I moduli si chiamano, non chiamano l'app. Piccole interfacce che l'app implementa (come `scs.Store`) vanno bene.
- **Monolite.** Niente modulo unico che trascina otel, grpc e cobra in chi vuole solo `authz`.

## Approcci considerati

| Decisione | Opzioni | Scelta | Perché |
|---|---|---|---|
| Struttura dei moduli | (a) modulo unico `rum` · (b) monorepo con più `go.mod` · (c) un repo per modulo in un'org | **(c)**, org `github.com/rum-go-framework` | Versioni indipendenti, ogni modulo ha le sue dipendenze. Costo accettato: rilasci coordinati quando una modifica tocca più moduli. |
| Utenti | (a) modulo che possiede la tabella `users` · (b) schema generato dallo scaffold | **(b)** | Lo schema cambia in ogni progetto. Il flusso (login, hash, sessione) è nei moduli, lo schema è dell'app. |
| Router / GraphQL | (a) modulo runtime tipo `rum.EnableGraphQL(r)` · (b) `server.go` generato | **(b)** | Il collegamento tra i pezzi resta codice dell'utente. Nei moduli vanno solo singoli middleware `func(http.Handler) http.Handler`. |
| CSRF | (a) gorilla/csrf · (b) token propri · (c) `http.CrossOriginProtection` | **(c)** | Libreria standard, nessun token da gestire nel frontend. |
| Interfaccia di autenticazione | (a) dichiarata nel codice generato · (b) in ogni modulo · (c) modulo minuscolo `authn` | **(c)** | Contiene anche la logica che compone gli autenticatori e il middleware, che è sensibile per la sicurezza: le correzioni devono arrivare a tutti. `session` e `apikey` importano `authn` solo per il tipo `Subject`. |
| Storage e mail | (a) astrazioni generiche tipo gocloud · (b) interfaccia propria + backend in sottomoduli che usano gli SDK ufficiali | **(b)** | L'interfaccia è nostra e piccola. Gli SDK pesanti finiscono solo in chi usa quel backend. |

## Principio guida (aggiornare `CLAUDE.md`)
La sezione "Rum is NOT a framework" diventa: **moduli piccoli sì, controllo del flusso no.** I moduli sono librerie con dipendenze minime, solo libreria standard quando possibile. Il codice generato collega i moduli ed è dell'utente. Lo scaffold riempie i template una volta sola e non introduce comportamento a runtime.

## Moduli

Tutti pubblici, con versioni `v0.x` finché le API non sono stabili.

**Percorso di import:** `github.com/rum-go-framework/<nome>`. L'org GitHub esiste già. `4Sigma/authz` resta dov'è, intatto.

### `authz`
- Si copia `github.com/4Sigma/authz` con tutta la storia (motore generico `Engine[R, A, S]`, solo libreria standard, sottopacchetto `zerologadapter`). Cambia solo il percorso del modulo, insieme a `imports_guard_test.go`. Vedi "Migrazione del codice esistente".

### `authn` (minuscolo, solo libreria standard)
```go
// Subject identifica chi fa la richiesta. Method distingue gli spazi di identificatori:
// in endomax le chiavi API appartengono ai dispositivi, non agli utenti.
type Subject struct {
    Method string // "session", "apikey", in futuro "oidc"
    ID     string
}

// Authenticator riconosce chi fa la richiesta.
// Subject{} && err == nil → nessuna credenziale presente (prova il prossimo)
// err != nil              → credenziali presenti ma non valide (→ 401, non provare oltre)
type Authenticator interface {
    Authenticate(r *http.Request) (Subject, error)
}

func AnyOf(a ...Authenticator) Authenticator

// Middleware: autentica la richiesta, costruisce l'AuthContext dell'app e lo mette nel context.
// required=false lascia passare le richieste anonime (rotte pubbliche con utente opzionale).
func Middleware[C any](a Authenticator, build func(ctx context.Context, s Subject) (C, error), required bool) func(http.Handler) http.Handler
func From[C any](ctx context.Context) (C, bool)
```
La funzione `build` generata fa uno `switch s.Method` e restituisce il contesto utente o il contesto dispositivo.

### `session`
- Contiene l'attuale `rum/session` (preset sicuro per scs: HttpOnly, Secure, SameSite=Lax, store obbligatorio).
- Aggiunge un autenticatore sessione che soddisfa `authn.Authenticator`, legge il subject dalla sessione e richiede il middleware `LoadAndSave` di scs già montato.
- `Login(ctx, subject)` chiama `RenewToken` (contro il session fixation) e salva il subject. `Logout(ctx)` distrugge la sessione.
- Un handler di login opzionale, con interfaccia lato app:
  ```go
  type CredentialStore interface {
      // FindByLogin restituisce subject e hash della password in formato PHC.
      // Utente inesistente → errore dedicato; l'handler esegue comunque una verifica fittizia contro un hash finto (tempo costante).
      FindByLogin(ctx context.Context, login string) (subject string, phcHash string, err error)
  }
  ```
- Ricaricare l'AuthContext dopo che cambiano i permessi resta compito dell'app: `build` viene chiamata a ogni richiesta, e una cache eventuale la decide l'app.
- *Scelte mie:*
  - Il preset aggiunge l'opzione `WithIdleTimeout`.
  - Il rate limit sul login sta nel `server.go` generato (`go-chi/httprate` sulla rotta di login), non nel modulo.
  - Revocare le connessioni WebSocket già aperte quando una sessione viene invalidata è fuori scope per la v1.

### `password`
- L'attuale `rum/crypto/phc` (Argon2id in formato PHC): `Hash`, `Verify`, `NeedsRehash`. *Scelta mia:* modulo separato, perché lo usano sia `session` sia il codice generato per la registrazione degli utenti.

### `apikey`
Token in stile GitHub:
- **Formato:** `<prefisso>_<parte casuale><checksum>`.
  - Il prefisso lo configura l'app (per esempio `myapp_`).
  - La parte casuale sono 30 caratteri base62 da `crypto/rand` (circa 178 bit).
  - Il checksum è un CRC32 della parte casuale, 6 caratteri base62.
  - Il checksum scarta subito i token malformati senza consultare il database, e il prefisso permette al secret scanning (per esempio di GitHub) di riconoscerli.
- `Generate(prefix) (plaintext string, hash [32]byte)`: il testo in chiaro si mostra una sola volta, nel database si salva solo `SHA-256(plaintext)`. Basta SHA-256 senza Argon2 perché il token ha già alta entropia.
- Un autenticatore che soddisfa `authn.Authenticator` e legge `Authorization: Bearer <token>`:
  - nessun header → `("", nil)`;
  - prefisso o checksum errati → errore;
  - altrimenti calcola SHA-256 e cerca il token con:
    ```go
    type Store interface {
        // LookupByHash: chiave sconosciuta, revocata o scaduta → errore. La logica di scadenza e revoca è dell'app.
        LookupByHash(ctx context.Context, hash [32]byte) (subject string, err error)
    }
    ```
- La ricerca per hash indicizzato non confronta mai segreti in chiaro, quindi non c'è un canale di timing sul segreto.

### `httpx` (middleware singoli, solo libreria standard)
Middleware che oggi si riscrivono in ogni progetto, ciascuno come `func(http.Handler) http.Handler`:
- health check (liveness, readiness, startup);
- timeout;
- gestione dello slash finale;
- rate limit (per IP, in memoria);
- scadenza della sessione per inattività (se non è coperta da `scs.IdleTimeout`);
- helper per le risposte JSON (l'attuale `rum/http`).

Il CSRF non sta qui: si usa direttamente `http.CrossOriginProtection`.

### `db`
Connessione a Postgres con pgx v5:
- creazione del pool di connessioni dalla config;
- tracer delle query (otel / log);
- mappatura degli errori pg in errori tipizzati, per esempio unique violation → `ErrConflict` e FK violation (oggi in `db_error.go`/`error.go`);
- helper per i test (`testdb`);
- paginazione.

Schema, query sqlc e migrazioni restano nello scaffold.

### Schema comune: interfaccia + backend in sottomoduli
`mail` e `storage` seguono lo stesso schema.
- **Modulo principale (solo libreria standard).** Contiene l'interfaccia, una piccola e nostra, più i backend che non richiedono dipendenze.
- **Un sottomodulo per ogni backend che ha dipendenze pesanti** (`go.mod` proprio nella sottocartella). Questi backend usano la libreria ufficiale del provider: chi non usa S3 non si porta dietro l'aws-sdk.

L'app dipende dall'interfaccia, e il codice generato sceglie il backend in base alla config.

### `mail`
```go
type Sender interface {
    Send(ctx context.Context, m Message) error
}
```
- **Nel modulo principale:**
  - backend SMTP (`net/smtp`);
  - backend terminale/log, per sviluppo e test;
  - rendering dei template (`html/template` + testo, i template li fornisce l'app).
- **Sottomoduli:** `mail/sendgrid` (SDK SendGrid), altri provider quando servono.
- Presente in tutti e 4 i progetti. Endomax ha già questa forma, con sendgrid, smtp e terminale.

### `storage`
Un'interfaccia propria e minima. Le librerie usate finora per astrarre filesystem, S3 e GCS (gocloud) sono enormi e non fanno sempre quello che serve.
```go
type Storage interface {
    Put(ctx context.Context, key string, r io.Reader, opts PutOptions) error
    Get(ctx context.Context, key string) (io.ReadCloser, ObjectInfo, error)
    Stat(ctx context.Context, key string) (ObjectInfo, error)
    Delete(ctx context.Context, key string) error
}
```
- **Nel modulo principale:** backend filesystem locale (`os.Root`, contro il path traversal) e backend in memoria per i test.
- **Sottomoduli:** `storage/s3`, con `aws-sdk-go-v2` e compatibile con MinIO tramite endpoint personalizzato. GCS si aggiunge solo quando serve.
- *Scelta mia:* URL firmati e listing **non** entrano nell'interfaccia comune. Ogni backend può esporli come metodi propri (per esempio `s3.Storage.PresignGet`), così l'interfaccia resta piccola. Se poi servono a tutti, si aggiungono.

### `pdf`
`4sigma/typstpdfgenerator`, già usato in 3 progetti: va solo spostato nell'org.

### `pubsub`
Un bus generico `Bus[T]` con `Publish`/`Subscribe`. Serve alle subscription GraphQL: fleet ha oggi tre bus in memoria quasi identici.
- Modulo principale: backend in memoria.
- Sottomodulo `pubsub/redis`: per più istanze del backend, riusa il Redis che c'è già per le sessioni.

### `otel`, `crypto`
Gli attuali `rum/otel` e `rum/crypto/block_cipher` si spostano nell'org (`otel`, `blockcipher`). `otel` concentra le dipendenze grpc e OTLP: chi non lo importa non le scarica.

### `oidc` (futuro)
Login con authorization code e PKCE: alla fine del flusso chiama `session.Login`. In più, un autenticatore Bearer che valida i JWT dell'IdP. Entrambi passano per `authn.Authenticator`, quindi nessuna modifica all'interfaccia.

### Migrazione del codice esistente (*scelta mia*)
- `authz`: si crea il nuovo repo `rum-go-framework/authz`, ci si pusha la storia di `4Sigma/authz` e poi si cambia il percorso del modulo. `4Sigma/authz` resta com'è: niente transfer, niente archiviazione.
- `rum/session` e `rum/crypto/phc` si copiano nei nuovi repo, poi si cancellano da `rum` senza shim di compatibilità. Endomax resta fermo sulla sua versione di rum e passerà ai nuovi moduli quando aggiorna.

### Cosa resta in `rum`
CLI e scaffold (`cmd/rum`, `internal/`, `templates/`) e `template_manager` (runtime del codice generato da `TemplatesGenerator`). In più, nuovo generatore `rum gen enum`, che prende il posto di `cmd/generate-enum` di platform e del codice enum di endomax: genera codice che resta dell'utente e non aggiunge dipendenze.

### Scartati (e perché)
- **Cache:** go-redis è già l'astrazione.
- **Avvio e ciclo di vita delle app:** sarebbe un layer da framework. Bastano errgroup + `signal.NotifyContext` nel codice generato.
- **Config, helper GraphQL, validatori:** vanno nello scaffold oppure sono troppo piccoli per un modulo.
- **Token monouso** (reset password, inviti): saranno parte dell'estensione futura di `session`. `http` per ora resta dove è.

## Scaffold

### Proprietà dei file generati (decisione 2026-11-14)
- `*_gen.go`, più i file non-Go la cui prima riga contiene `Code generated by rum. DO NOT EDIT.` (docker-compose.yml, Dockerfile.dev, .air.toml; il compose si personalizza in `docker-compose.override.yml`, che rum non tocca): `DO NOT EDIT`, di rum. Ogni `rum scaffold` li riscrive; se la feature è disattivata li cancella. Sono funzioni con dipendenze esplicite (handler GraphQL, login/logout/me, middleware trusted proxy, comandi migrate/test-email, sezioni di config infrastrutturali).
- Tutto il resto viene generato una volta e poi è dell'utente: router, main, config dell'app, AuthContext, policy, schema/migrazioni/query/store degli utenti, resolver. La tabella utenti è dominio dell'app.
- Il router dell'utente monta gli handler generati. Una feature attivata dopo genera il suo `_gen.go`, ma va montata a mano (rum stampa un suggerimento).

### Flag in `rum.yaml` (si possono cambiare e rigenerare)
```yaml
scaffold:
  features:
    graphql: true          # gqlgen
    subscriptions: true    # transport WebSocket di gqlgen; richiede graphql
    auth: [session, apikey]
```
Regole di validazione (`internal/config`), *scelte mie*:
- `subscriptions` richiede `graphql`.
- `subscriptions` richiede anche `session` in `auth`. Le subscription si autenticano solo con il cookie: i browser non possono inviare `Authorization` sul WebSocket. L'autenticazione con chiave API via `connection_init` resta per il futuro.
- `openapi` è **fuori scope** per ora, e il validatore lo rifiuta come chiave sconosciuta.
- `authz` e `internal/authzpolicy` vengono generati sempre quando `auth` non è vuoto. Nessuna funzionalità "richiede un utente": GraphQL può essere pubblico.

Persistenza, *scelte mie*:
- Postgres + sqlc con pgx/v5, come già fanno i template (`sqlc.yaml.tmpl`).
- Lo store delle sessioni è **Redis** (`scs/goredisstore`), come in tutti e 4 i progetti. Redis entra quindi nel docker-compose generato.
- Lo strumento per applicare le migrazioni lo sceglie chi implementa.

### File generati (in aggiunta all'infrastruttura attuale)
- `internal/apps/web/server.go`: router chi con i middleware di base presi da endomax (RequestID, RealIP, health, logger, NoCache, Compress, Recoverer, otelhttp, CORS). Contiene un gruppo pubblico e un gruppo autenticato con `authn.Middleware`, le rotte di login e logout se `session` è attiva, e `mountGraphQLRoutes` se `graphql` è attivo.
- `internal/auth/`: costruisce gli autenticatori scelti e li combina con `AnyOf`. Contiene il tipo `AuthContext` e la funzione `buildAuthContext`, entrambi come stub da completare.
- `internal/authzpolicy/`: scheletro di registrazione dell'engine `authz` con una policy d'esempio.
- Migrazione `users` (più `api_keys` se `apikey` è attivo), query sqlc e gli adattatori che implementano `session.CredentialStore` e `apikey.Store`.
- Con `graphql`: `gqlgen.yml`, `graph/schema.graphqls`, resolver vuoto, playground.
- Con `subscriptions`: `transport.Websocket` con **`CheckOrigin` limitato alle origini CORS configurate** (contro il cross-site WebSocket hijacking) e con l'autenticazione verificata sulla richiesta di upgrade, che passa per il gruppo autenticato e porta il cookie di sessione.

### Fuori dallo scaffold
Dopo la generazione il progetto non dipende dalla CLI `rum`. Dipende solo dai moduli scelti, ognuno sostituibile.

### Altro che lo scaffold genera (comune a tutti i progetti)
- CLI cobra + viper con `root`, `serve`, `user create` (primo admin) e `test-email`.
- Config divisa in sezioni, ognuna con il suo `Validate()`, sul modello di fleet.
- Router chi con `http.CrossOriginProtection` per il CSRF.
- GraphQL: gqlgen con presentatore degli errori, paginazione e lo scheletro dei dataloader (dataloadgen).
- Infra: `Dockerfile`/`Dockerfile.dev` (air), `run_sqlc.sh`, `infra/db/init_db`, script di backup, pipeline CI.

## Fasi
0. Aggiornare `CLAUDE.md` con il nuovo principio guida.
1. Org e repo: creare `rum-go-framework` e spostarci `authz`.
2. `authn`, `password`, `session`, `apikey`, con test (sono pacchetti sensibili per la sicurezza: review dedicata).
3. `httpx`, `db`, `mail`; spostamento di `pdf`.
4. Scaffold: flag `features`, `server.go`, cartella auth, migrazioni e adattatori, gqlgen e subscription, CLI, config, infra.
5. `storage` (modulo principale + `storage/s3`).
6. Futuro: `oidc`, TOTP, inviti, conferma email, frontend.

**Repo pubblici su GitHub** (`github.com/rum-go-framework`).

## Lasciato a chi implementa
Nomi esatti di funzioni e file, versioni di chi e gqlgen, struttura interna dei template, valori di default di Argon2 (si parte da quelli attuali di `crypto/phc`), formato degli errori HTTP 401/403 (si parte da `http.JSONResponse`).
