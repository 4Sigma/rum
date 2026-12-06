# Paginazione: modulo `page` + plugin sqlc

Data: 2026-12-06 · Stato: bozza da approvare (rivista dopo builder check)

## Perché

L'attuale `db.NewPage`/`PageInfo` è LIMIT/OFFSET + `COUNT(*)`: lento sulle pagine profonde, instabile con
inserimenti concorrenti (duplicati/salti), `COUNT` spesso la query più cara. In più vive in `db`, quindi
GraphQL/gRPC non possono usarlo senza tirarsi dietro pgx.

Gli utenti finali vogliono due cose diverse:

1. **Pagine numerate** stile `1 … 48 49 50 … 445`: le sanno usare tutti.
2. **Cursori** per ricerca e scroll infinito.

Vogliamo un unico tipo di richiesta, costruito da qualunque trasporto (REST/OpenAPI, GraphQL, gRPC) e passato
tipizzato fino allo store, con il keyset sotto in entrambi i casi.

## Obiettivi

- Un tipo concreto generico `page.Request[S, K]`: `S` è l'enum applicativo dei campi ordinabili, `K` la chiave
  del cursore. Niente `any`, niente mappe stringa→stringa tra trasporto e store.
- Pagine numerate implementate con keyset: prima/ultima pagina e pagine vicine costano O(limit) a qualunque
  profondità.
- Ordinamento libero tra i campi che lo sviluppatore abilita, ASC e DESC.
- Adattatori per REST, GraphQL (Relay), gRPC (AIP-158).
- Guida **in inglese** nel README del modulo: quando usare pagine numerate, quando cursori, perché.
- Plugin sqlc che genera le query keyset statiche, validate da sqlc stesso.

## Non-obiettivi

- Filtri dinamici (WHERE arbitrari dal client): fuori scope, restano query sqlc scritte a mano.
- Ordinamento su più campi scelti dal client (`sort=price,name`): un campo + tie-breaker.
- Costruire SQL a runtime (`db.Seek` è stato scartato a favore del plugin).

## Anti-obiettivi

- Diventare un framework: il modulo non monta route, non esegue query, non conosce lo schema.
- SQL injection dall'ordinamento: nessun nome di colonna arriva mai dal client.
- Una paginazione che "quasi" funziona: righe duplicate o perse fra pagine, ordinamento non deterministico.

## Approcci considerati

- **A — un tipo generico per entrambe le modalità (scelto).** Pagine numerate = cursore + salto relativo +
  numero di pagina. Una firma dello store, tipizzata fino in fondo.
- B — due tipi (`PageRequest`, `CursorRequest`): due metodi nello store, il trasporto deve scegliere. Scartato:
  contraddice "un'unica interfaccia".
- C — interface Go `Paginator`: il tipo concreto si perde dietro il dispatch. Scartato.

Lato SQL:

- `ORDER BY CASE WHEN @sort = …` in sqlc: compila ma uccide l'uso dell'indice. Scartato.
- `db.Seek` (builder SQL a runtime): funziona, ma SQL non ispezionabile né validato. Scartato.
- **Plugin sqlc a due passaggi (scelto)**, vedi sotto.

## Parte 1 — modulo `github.com/rum-go-framework/page`

Solo stdlib. `db.NewPage`/`PageInfo` vengono rimossi (modulo v0, nessun utente esterno).

### Tipo richiesta

```go
type Request[S ~string, K any] struct {
	Limit  int   // 1..MaxLimit; fuori range → clamp (0 → DefaultLimit, >Max → MaxLimit)
	Sort   S
	Desc   bool
	After  *K    // ancora keyset; al più uno tra After e Before
	Before *K
	Skip   int   // righe da saltare dopo l'ancora (o dall'inizio se non c'è ancora)
	Last   bool  // "ultima pagina": ordinamento invertito, nessuna ancora
	Page   int   // numero di pagina corrente per la UI; 0 = modalità cursore
}
```

Regole:

- Pagina vicina (±k): ancora = bordo della pagina corrente (`After` = ultima riga per +k, `Before` = prima riga
  per -k), `Skip = (k-1)*Limit`; con `Before` l'OFFSET si applica alla query invertita, quindi è simmetrico.
  Il token porta il numero di pagina di destinazione: `Page` non si calcola, viaggia nel token. `Skip` relativo è
  limitato a `MaxSkipPages*Limit` (proposta: 5 pagine) — oltre è un salto assoluto.
- Salto assoluto a pagina N (numero digitato): nessuna ancora, `Skip = (N-1)*Limit` → OFFSET vero. Limitato a
  `MaxOffset` righe (proposta: 100 000) per evitare `OFFSET 10M` come DoS; oltre → errore di validazione.
- Ultima pagina: `Last = true`. Con totale noto la query invertita usa `LIMIT total % Limit` (o `Limit` se il
  resto è 0), così l'ultima pagina ha le stesse righe che avrebbe con la numerazione dall'inizio e la 444 si
  raggiunge con `Before` + `Limit` pieno. Senza totale "ultima" = ultime `Limit` righe, senza numero.
- `?page=N` assoluto non porta token: funziona con qualunque sort.
- Con inserimenti concorrenti il numero di pagina può scostarsi di poco dalla realtà: accettato, nessuna riga
  viene duplicata o persa nella navigazione per ancora.

### Token

Opaco: `base64url(JSON{v, s, d, k, b, p})` (versione, sort, desc, chiave, before, page). Decodifica rigorosa
(campi sconosciuti → errore). Se `s`/`d` del token non corrispondono a quelli richiesti → errore (il client ha
cambiato ordinamento: deve ripartire dalla prima pagina). Non firmato: manomettere il token produce solo
un'altra pagina valida dei dati che l'utente può già vedere. Errori di decodifica → `ErrInvalidCursor`, che i
trasporti mappano su 400 / `INVALID_ARGUMENT`.

### Adattatori (costruiscono `Request`)

Ciascuno riceve la lista dei sort ammessi (`[]S`) e il default; un sort non ammesso → `ErrInvalidSort`.

- `FromQuery(url.Values, …)`: `?limit=&sort=&order=asc|desc&cursor=&page=&last=1`.
- `FromRelay(first, after, last, before, …)`: GraphQL Relay connection args.
- `FromToken(pageToken, pageSize, orderBy, …)`: gRPC AIP-158.

### Risultato

```go
type Result[T any] struct {
	Items      []T
	Next, Prev string // token, "" se assente
	Page       int    // 0 in modalità cursore
	Total      int64  // -1 se sconosciuto
	TotalCapped bool  // Total è un limite inferiore ("1000+")
}

func Build[T any, S ~string, K any](rows []T, req Request[S, K], keyOf func(T) K) Result[T]
```

`Build` riceve `Limit+1` righe: toglie quella in più (→ esiste pagina successiva), le rigira se la query era
all'indietro/`Last`, calcola i token. `Result.Window(total)` (o funzione equivalente) produce la sequenza
`1 … 48 49 50 … 445` come dati (numero, token, corrente, ellissi), non HTML.

Totale: facoltativo per chiamata, deciso dall'app. Il plugin genera un count limitato (cap di default
10 000 righe, `TotalCapped = true` se il cap è raggiunto). Count non eseguito → `Total = -1` e la UI mostra
`1 … 48 49 50 …` senza ultima pagina numerata.

### Guida (README in inglese)

- Pagine numerate: cataloghi, risultati da scorrere/confrontare, back-office; l'utente vuole "pagina 3".
- Cursori: feed, scroll infinito, API, export, dati che cambiano spesso.
- Perché keyset e non OFFSET, costo del totale, cosa succede con inserimenti concorrenti.
- Requisiti dell'indice: `(campo_sort, id)` per ogni sort abilitato.
- Esempi completi per REST, GraphQL, gRPC.

## Parte 2 — plugin `sqlc-gen-rum-paginate` (process plugin, Go)

### Annotazione

```sql
-- name: ListProducts :many
-- paginate: price, name, created_at
SELECT * FROM products WHERE shop_id = @shop_id;
```

Tie-breaker: il catalogo dei plugin **non espone le chiavi primarie**, quindi è esplicito:
`-- paginate: price, name by id`, default `id`. Deve essere NOT NULL e unico (responsabilità di chi scrive la
query; il plugin verifica solo NOT NULL). Il plugin verifica che ogni campo esista tra le colonne della query.

La query base non deve terminare con `ORDER BY`/`LIMIT`/`OFFSET` (errore del plugin). Per non dover analizzare
il testo (rilevare `WHERE`, gestire JOIN/CTE/GROUP BY) il plugin **avvolge** la query base:
`SELECT * FROM (<base>) p WHERE (p.f, p.id) > (…) ORDER BY p.f, p.id LIMIT … OFFSET …`. Postgres appiattisce le
subquery semplici e usa l'indice; con GROUP BY/UNION resta corretto ma senza indice (documentato).

Parametri: `Query.text` arriva con `$1..$n`; sqlc non permette di mescolare posizionali e nominati, quindi il
plugin ricostruisce `sqlc.arg(nome)` per i parametri esistenti (da `Query.params`) e aggiunge i nuovi con cast
esplicito dal tipo della colonna (`sqlc.arg(after_price)::numeric`), così sqlc li tipizza correttamente e la
forma a tupla, quella che usa l'indice, resta. **L'uso dell'indice è obbligatorio**, non facoltativo.

### ASC/DESC non raddoppia le query

Con il confronto a tupla, ASC-avanti e DESC-indietro hanno la stessa forma. Bastano **4 query per campo**:

| Forma | Usata per |
|---|---|
| `ORDER BY f, id LIMIT $n` | ASC prima pagina · DESC ultima pagina (rigirata) |
| `ORDER BY f DESC, id DESC LIMIT $n` | DESC prima pagina · ASC ultima pagina (rigirata) |
| `AND (f, id) > (@f, @id) ORDER BY f, id LIMIT … OFFSET …` | ASC avanti · DESC indietro (rigirata) |
| `AND (f, id) < (@f, @id) ORDER BY f DESC, id DESC LIMIT … OFFSET …` | DESC avanti · ASC indietro (rigirata) |

Più 1 query di count limitato per query annotata: `SELECT count(*) FROM (<base> LIMIT @cap) t`.
Il tie-breaker segue sempre il verso del campo (necessario perché la tupla usi l'indice).

Le colonne nullable non sono supportate come campo di sort (la tupla con NULL esclude righe): errore del plugin.

### Validazione: due passaggi sqlc

1. **Passaggio 1** (config `sqlc.paginate.yaml`): solo le queries scritte a mano → plugin, con `out` uguale
   alla cartella del package Go di sqlc → scrive lì `paginate_gen.sql` (varianti come normali query sqlc,
   `-- name: ListProductsByPriceAfter :many`, …) e `paginate_gen.go`. Il passaggio 1 non legge mai il proprio
   output (lista esplicita di file/cartelle).
2. **Passaggio 2** (config principale): queries a mano **+** `paginate_gen.sql` → `gen: go` standard.
   sqlc valida e tipizza le varianti come qualunque query (con `database:` configurato anche contro un Postgres
   vero). Struct, Params e tipi sono quelli di sqlc, nello stesso package: nessun conflitto di cartelle.
3. `paginate_gen.go`: per ogni query annotata il tipo sort (`ListProductsSort`, costanti per campo) e un metodo
   `ListProductsPage(ctx, args, page.Request[ListProductsSort, Row]) ([]Row, error)` che sceglie la variante e
   restituisce le `Limit+1` righe così come escono dalla query. La chiave a questo livello è il **tipo riga sqlc
   stesso**, di cui contano solo i campi di sort e spareggio: il plugin non deve dichiarare tipi Go (override,
   `pgtype` vs `sql.Null*`), accede ai campi per nome e lascia risolvere i tipi al compilatore. Ogni variante ha
   il suo tipo `…Row` se la query non è `SELECT *` di una tabella: i campi sono identici, quindi il dispatcher li
   converte (`Row(r)`) nel tipo della prima variante. Token e `page.Build` stanno al livello applicativo, non qui.
   Se i nomi generati da sqlc non coincidono il codice non compila: il passaggio 2 è il test.
4. Test di integrazione in `rum` (con `dbtest`): esegue le varianti generate su dati veri, verifica che la
   navigazione avanti/indietro/salto/ultima non duplichi né perda righe, e con `EXPLAIN` che usi l'indice.

`rum scaffold` genera `sqlc.paginate.yaml` e il target `just generate` che esegue i due passaggi in ordine.

### Due livelli (deciso) e dove stanno (DDD)

La paginazione **non è modello di dominio**: "pagina 3, 50 righe, per prezzo" è un bisogno della vista, non
linguaggio del business. Seguendo Evans (Repository = collezione di aggregati) e la separazione comandi/query
(Vernon, CQRS):

- Il **Repository di dominio non pagina** e nel package delle entità non entra né `page` né alcun cursore.
- La paginazione vive nel **livello applicativo, lato lettura**: un query service la cui porta riceve la
  richiesta paginata e restituisce **DTO di lettura** (`ProductView`), non aggregati. Le letture non idratano
  aggregati.
- Eccezione: un ordinamento che è concetto di business ("i più venduti") può entrare nel linguaggio comune del
  dominio; la meccanica della pagina resta fuori.

```go
// livello applicativo, lato lettura
type ProductSort string
type ProductKey struct{ Price decimal.Decimal; ID int64 }
type ProductPage = page.Request[ProductSort, ProductKey]

type ProductQueries interface { // porta
	ListProducts(ctx context.Context, shopID int64, p ProductPage) (page.Result[ProductView], error)
}
```

L'adapter Postgres implementa la porta e converte in poche righe: `ProductSort` → `ListProductsSort`,
`ProductKey` → riga sqlc con `Price`/`ID` valorizzati; poi righe sqlc → `ProductView` e
`page.Build(views, req, keyOf)`. Tipi sqlc/pgx non escono dall'adapter. Il modulo `page` nel livello applicativo
non contamina: è un tipo generico solo stdlib, come `time.Time`.

## Parte 3 — collocazione in rum

**Ecosistema** (usabili senza rum):

- `rum-go-framework/page`: modulo della Parte 1.
- `rum-go-framework/sqlc-gen-paginate`: plugin della Parte 2, rilasciato come **WASM** (URL + sha256 nel config
  sqlc: niente da installare, riproducibile, sandboxed). La variante process serve solo a sviluppare il plugin.

**Scaffold, lato sqlc** (`internal/repository/postgresql/sqlc/`):

- `sqlc.paginate.yaml`, di rum (header): passaggio 1, legge `sql/*.sql`, scrive `paginate_gen.sql` e
  `paginate_gen.go` nella cartella del package `sqlc`.
- `sqlc.yaml` resta **dell'utente** (overrides, emit_*): il template include già `paginate_gen.sql` tra le
  queries. Nessuna migrazione per progetti esistenti: non ce ne sono (sviluppo pieno).
- `generate.go` diventa **di rum** (`generate_gen.go`): due righe `go:generate`, passaggio 1 poi 2.
- Sempre attivo con Postgres, nessun flag in `rum.yaml`: senza annotazioni il plugin non produce query.

**Scaffold, GraphQL** (di rum): `graph/page_gen.graphqls` con `PageInfo` (Relay) e `PageLink` (finestra
numerata); `graph/page_gen.go` con la conversione pura `page.Result` → `PageInfo`/link. Le connection per entità
sono schema dell'app.

**Esempio generato una volta (dell'utente), solo con Auth attivo:** lista utenti da back-office end-to-end —
query `ListUsers` con `-- paginate: email, created_at`, `internal/service/users.go` (lato lettura: `UserSort`,
`UserKey`, `UserView`, `UserPage`), metodo nell'adapter, resolver `users(first, after, sort)`. Serve da modello
da copiare: senza un esempio funzionante i due livelli e i due passaggi non si capiscono.

**Correzione al layout di riferimento:** `README_TEMPLATES.md` prevede `internal/domain/pagination.go`: da
rimuovere, la paginazione sta nel lato lettura (`internal/service`).

**Non fa:** rum non scrive le query paginate né sceglie i campi ordinabili: sono annotazioni nell'SQL dell'app.

## Esito dello spike (2026-12-07)

Verificato con sqlc v1.30.0, Postgres 18.7, plugin process in Go:

- Il plugin riceve `Query.text` con i parametri già riscritti in `$n` e `SELECT *` espanso; i commenti (incluso
  `paginate: …`) arrivano; le colonne hanno tipo e tabella. Le serial arrivano come `bigserial`: il cast va
  mappato al tipo sottostante (`bigint`).
- Il passaggio 2 accetta la subquery avvolta e tipizza tutto: `AfterPrice pgtype.Numeric`, `AfterID int64`,
  `Skip`/`FetchLimit int32`; con `SELECT *` di una tabella restituisce il modello (`[]Product`).
- I file del plugin (`paginate_gen.sql`, `paginate_gen.go`) sopravvivono al passaggio 2 identici e
  `go build` passa con `paginate_gen.go` nello stesso package.
- **Indice: confermato.** 200k righe, indice `(shop_id, price, id)`: la variante avvolta produce lo stesso piano
  della query scritta a mano, `Index Scan` con `Index Cond: shop_id = 5 AND ROW(price, id) > ROW(…)`, nessun nodo
  Sort, 0,3 ms.
- Ricostruzione dei nomi da `$n`: funziona via `Query.params`, ma servono due regole:
  - un nome univoco per ogni numero di parametro (`shop_id = $1 OR shop_id = $2` riceve due volte `shop_id`:
    il secondo diventa `shop_id_2`); parametri senza nome → `arg_<n>`; `sqlc.narg` va preservato;
  - i parametri del cursore hanno un prefisso riservato (`page_after_price`, `page_fetch_limit`, …): se la query
    base usa già quel prefisso il plugin dà errore.
- Invocazione process: `cmd` deve essere un eseguibile (`go run` non funziona come cmd); irrilevante per gli
  utenti, che usano il WASM.

## Lasciato al builder

- Nomi esatti di funzioni/costanti, struttura dei file nel modulo.
- Formato dei messaggi di errore.
- Struttura interna del plugin (uso di `plugin-sdk-go` o decodifica protobuf diretta).

## Ordine di lavoro

1. Modulo `page` + guida + rimozione di `db.NewPage`.
2. Spike plugin (1 ora): verifica dei punti a rischio.
3. Plugin + test di integrazione.
4. Integrazione in `rum scaffold` (Parte 3) + esempio lista utenti.
