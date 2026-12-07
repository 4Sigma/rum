# Migrazioni con tern al posto di goose — design breve

Data: 2026-12-07 · Stato: approvato

## Intento

rum genera migrazioni goose con un sottocomando `app migrate`. Lo standard dell'utente è
tern, e mile (il primo progetto rum, ora usato come banco di prova per la multi-tenancy) è
già passato a tern con un container di migrazione separato. Finché rum genera goose, mile
non può tornare a essere un progetto rigenerabile con `rum scaffold`. Inoltre tern permette
variabili nell'SQL (`{{.app_role}}`), necessarie per le grant al ruolo app quando arriverà
la separazione dei ruoli DB.

## Obiettivi

- tern sostituisce goose (non è un'opzione in più).
- Le migrazioni del progetto generato le applica un container `migrate` separato in
  docker-compose; `backend` parte solo dopo che `migrate` è terminato con successo.
- In sviluppo si possono lanciare a mano senza installare nulla oltre a Go/Docker.

## Non obiettivi

- Separazione dei ruoli DB (owner/app, `*_DB_ADMIN_*`, `{{.app_role}}`): passo successivo,
  con la multi-tenancy. Qui tern usa l'unico utente DB esistente (`<PREFIX>_DB_*`).
- Uso di tern come libreria dentro il binario.

## Approcci

| | Approccio | Trade-off |
|---|---|---|
| **A (scelto)** | tern CLI in un'immagine `migrate` dedicata | Meno codice generato (sparisce `migrate_gen.go`, il pacchetto `migration`, goose); identico a mile. Due immagini; a mano serve `tern` (via `go run` o il container). |
| B | tern come libreria, sottocomando `app migrate` | Un'immagine sola, migrazioni nel binario. Più codice generato; mile dovrebbe cambiare. |

Scelta dell'utente: A.

## Design

- Migrazioni in `backend/internal/repository/postgresql/migration/`, formato tern:
  `001_extensions.sql`, `002_users.sql`, `003_api_keys.sql`, parte down dopo
  `---- create above / drop below ----`. sqlc legge già questo formato.
- `tern.conf` nella stessa cartella (file dell'utente, scritto una volta): connessione da
  `{{env "<PREFIX>_DB_*"}}`.
- `backend/Dockerfile.migrate` (di rum, con header): stage che fa
  `go install github.com/jackc/tern/v2@v2.2.1`, immagine alpine con il solo binario e la
  cartella delle migrazioni, `ENTRYPOINT ["tern", "migrate", "-c", "tern.conf", "-m", "."]`
  (argomenti extra come `--destination -1` si accodano).
- docker-compose: servizio `migrate` (env da `backend/.env`, `<PREFIX>_DB_HOST=db`, dipende da
  `db` healthy); `backend` dipende da `migrate` con `service_completed_successfully`.
- Spariscono: `cmd/migrate_gen.go`, la riga `newMigrateCmd` in `cmd/root.go`,
  `migration/migration.go` (embed), goose da `go.mod`.
- Progetti esistenti: il template di `migrate_gen.go` resta vuoto, così `rum scaffold` cancella
  la vecchia copia; la documentazione spiega a mano il resto (riga in `root.go`,
  `migration.go`, conversione dei file goose al formato tern: un file goose letto da tern
  eseguirebbe anche la parte Down).
- Documentazione da aggiornare: README di rum, README generato, `docs/enabling-features.md`,
  CLAUDE.md di rum.

## Lasciato a chi costruisce

Testo esatto della documentazione e dei commenti; come lanciare tern a mano nel README
generato (`docker compose run --rm migrate` e/o `go run github.com/jackc/tern/v2@v2.2.1`).
