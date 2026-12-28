# Windshift on Workers and D1

**Run the editable application locally.** This runs the
Windshift Svelte application, Go HTTP server and background services on a
loopback Cloudflare simulator. It supports installation, login, editing,
users, permissions, REST, attachments and local email. The target is the
HTTP application, clients using HTTP, and Cloudflare service bindings.
SSH, LDAP and mailbox polling are outside this port. Playwright reached a
successful response for all **577 documented REST v2 and 266 registered
REST v1 operations** on both the simulator and a native build. It also
exercised **642 browser v2 operations**, including the 577 shared with
REST v2, and **747 older browser API routes** on both targets. These are
selected scenarios with simulated integrations. Full feature parity is
still unverified. The compact build fits the published Worker size limit.
Memory, CPU, data consistency and job recovery still need a hosted trial.

[Run locally](#run-locally) · [Architecture](#what-runs-where) ·
[Playwright results](#local-evidence) · [Hosted limits](#hosted-limits) ·
[Production plan](#plan-for-production)

## Use the application

1. Open the [editable Cloudflare board](http://127.0.0.1:8787/workspaces/1/board)
   and create your administrator. On step 3 choose **Skip and open Windshift**
   to go directly to the five cards. If you continue, **Skip for now** works
   on both the source control and workspace steps. On later visits sign in
   with the account you created.
2. Click a card to edit its title, description or comments. Use **Add card**
   to create one. The default workflow allows Open → In Progress → Done
   and Open → Done. To reopen completed work, configure a reverse transition.
3. Manage accounts from [Administration → Users](http://127.0.0.1:8787/admin/users).
   Review workspace roles before adding users. By default Everyone can
   view and edit the sample workspace. Assigning Editor explicitly can
   restrict editing while leaving Viewer open to everyone signed in.

[The public board](http://127.0.0.1:8787/board/cloudflare) is a published,
read-only collection. Use the `/workspaces/1/board` link in its header to
open the editor. The viewer stays read-only when signed in.
**Treat the sample CF workspace as public.** It publishes matching cards
to anonymous viewers on the local server. Restricting Viewer and Editor
does not unpublish the collection. Use a separate private workspace or
the empty installation for private data.

For a stock first run, start the **empty** installation below. Create your
own workspace in the wizard. The empty installation has no Cloudflare
workspace, published collection or user accounts. Use `localhost` for
passkeys. Keep the same hostname and port when returning to that instance.

## Run locally

Use the versions in [go.mod](../../go.mod) and
[frontend/package.json](../../frontend/package.json). The verified versions
are Go 1.27.5, Node 26.15.1 and npm 11.21.3. From the repository root, run

```sh
npm --prefix frontend ci
npm --prefix frontend run build
npm --prefix deploy/cloudflare ci
npm --prefix deploy/cloudflare run dev
```

The last command compiles the Workers and starts the simulator. Stop with Ctrl+C.
The administrator's `POST /api/shutdown` also signals the local launcher
through a private binding. The launcher asks the installation to drain
its services before disposing of the simulator. Use
`npm --prefix deploy/cloudflare start` to reuse an existing build. Rebuild
the frontend before the Worker when changing Svelte, since the Worker embeds
the UI entry document.

For a smaller build, put `wasm-opt` from
[Binaryen 134.a](https://github.com/WebAssembly/binaryen/releases/tag/version_134.a)
on PATH or set `WASM_OPT` to the executable's absolute path. After the same
dependency and frontend steps, run

```sh
npm --prefix deploy/cloudflare run build:compact
npm --prefix deploy/cloudflare run size -- --check
npm --prefix deploy/cloudflare run profile
npm --prefix deploy/cloudflare start
```

`npm --prefix deploy/cloudflare run dev:compact` combines the compact build
and launch. The two builds share the same output directory. Either can
reopen the same installation after the previous launcher exits. The
standard build needs no Binaryen and is too large to upload. Both run
the same HTTP application.

`size` reports the uncompressed size, estimated gzip size and minimum
linear memory of each of the three Workers. `-- --check` fails above
64 MiB per Worker. `profile` runs [cf workers check](https://developers.cloudflare.com/api/tooling/workers/check/)
on the local modules, writing `build/{app,models,database}.cpuprofile`.
These checks neither contact a Cloudflare account nor measure request
CPU on the hosted service.

| Run mode | Command after building | Local state under `deploy/cloudflare/.cloudflare/` |
| --- | --- | --- |
| Resume the sample | `npm --prefix deploy/cloudflare start` | `state/` |
| Clean Windshift install without the sample | `npm --prefix deploy/cloudflare start -- --empty` | `empty/` |
| New independent database and buckets | `npm --prefix deploy/cloudflare start -- --fresh` | A new `fresh-*` directory on every launch |
| Passkeys on a separate clean install | `npm --prefix deploy/cloudflare start -- --empty --localhost --port 8788` | `empty/`, served at [localhost:8788](http://localhost:8788/) |

Combine `--fresh` and `--empty` for a new unseeded installation. A different
port alone reuses the same state. Each installation holds an exclusive
[file lock](https://www.sqlite.org/lang_transaction.html#deferred_immediate_and_exclusive_transactions)
on an empty `launcher.lock` via [Node SQLite](https://nodejs.org/api/sqlite.html).
A second launcher using that directory stops before applying migrations.
The lock releases on exit. Do not remove it while the server is running.
Separate launches generate their SQL in separate temporary directories.
Use the exact host printed by the launcher. Windshift disables WebAuthn on
IP addresses. The `--localhost` option keeps the listener on loopback and
enables a domain-based relying party.

Use `--https` for flows that require a secure callback URL. For example,
`npm --prefix deploy/cloudflare start -- --localhost --https --fresh --port 8790`
starts an independent installation at [https://localhost:8790](https://localhost:8790/).
It uses [Miniflare's shared self-signed certificate](https://developers.cloudflare.com/workers/testing/miniflare/get-started/).
Use a disposable browser profile. Do not install this certificate as a
trusted root or use it to protect real data. Windshift sets secure cookies
and HSTS on this listener. Use distinct hosts or browser profiles for
independent installations because browser cookies are shared across ports.

The native opt-ins `--mcp` and `--enable-coding-agent` are also available.
For example, to use the MCP HTTP endpoint with a disposable installation,
run `npm --prefix deploy/cloudflare start -- --empty --fresh --localhost --mcp --port 8789`.
The endpoint requires a bearer token with `mcp:access` and the appropriate
tool scopes. The coding-agent option enables runner orchestration only.
It neither starts a runner nor provisions a model.

### Connect a specific HTTPS provider

Windshift's server-side integrations are offline by default. To let a local
installation contact a provider, pass `--allow-https` once per trusted DNS
hostname. For example, the following uses reserved example domains.

```sh
npm --prefix deploy/cloudflare start -- --empty --fresh --localhost --port 8790 --allow-https login.example.invalid --allow-https api.example.invalid
```

Replace the example names with the provider's actual hosts only when you
intend to send requests. The list applies to the entire installation,
including scheduled syncs, plugins, workspace actions and notifications.
Use a private installation and a test account. Keep credentials out of
commands and Git. Only HTTPS on the standard port is supported. The list
does not include subdomains automatically. Configure callback URLs against
the exact origin and use `--https` if the provider requires it.

The launcher gives a separate [outbound Worker](provider.mjs) a restricted
[workerd network binding](https://github.com/cloudflare/workerd/blob/main/src/workerd/server/workerd.capnp).
It checks the parsed destination, filters resolved IP addresses, uses TLS
certificate verification and returns [redirects](https://developers.cloudflare.com/workers/runtime-apis/request/)
to the Windshift client. The client's own host, path and redirect rules
still apply. This option controls server requests. Browser navigation to
an identity provider is independent. The local checks used simulated
responses in place of the network binding. No real accounts were exercised.

### Apply an operator policy

Pass `--operator-policy` with a path relative to `deploy/cloudflare` or an
absolute path. For example, save the following as
`deploy/cloudflare/.cloudflare/policy.json` after the first run.

```json
{
  "deny": ["instance_lifecycle", "server_scripts"],
  "limits": { "attachment_bytes": 1048576, "blob_bytes": 10485760 }
}
```

Run `npm --prefix deploy/cloudflare start -- --fresh --port 8789 --operator-policy .cloudflare/policy.json`.
The [native operator controls](../../internal/operatorcontrols/README.md)
validate this file before migrations. Supply the file again on restart.
The simulator always disables LDAP. It rejects host-directory import slots,
SMTP credentials and managed mail targeting a different relay. Numeric
limits and usage are visible to an administrator at `/api/v2/operator-controls`.

### Test outgoing email locally

In [Administration → Channels](http://127.0.0.1:8787/admin/channels),
configure **Notification Mail**. The simulator displays **Cloudflare Email
Service**. Enter a sender such as `windshift@example.invalid`. Send a test
email, enable the channel and save changes. Leave real addresses and
credentials out of the simulator. The UI sets the reserved transport
identifier `mail.example.invalid:587` in the existing channel format.
The server rejects other hosts, credentials and TLS verification overrides.

The [local Email Service binding](https://developers.cloudflare.com/email-service/observability/local-development/sending/)
captures the original MIME messages. No messages leave the simulator, and
no SMTP server or account is needed. Look for `.eml` files under
`<state>/tmp/email/` while it runs. Open invitations in a separate browser
profile to avoid sharing your admin session. Treat the messages as private.
They may contain valid one-time links. Miniflare normally removes its mail
directory on shutdown. This verifies application behavior and template
rendering only. It does not test an SMTP connection or real delivery.

### Submit a test email over HTTP

Cloudflare's [local routing endpoint](https://developers.cloudflare.com/email-service/observability/local-development/routing/)
accepts **unauthenticated** test deliveries on loopback. The launcher leaves
it off by default. Use a disposable installation for this exercise.

1. Run `npm --prefix deploy/cloudflare start -- --fresh --email-routing --port 8789`
   and complete setup at [127.0.0.1:8789](http://127.0.0.1:8789/).
2. Create an inbound **Email** channel in Administration → Channels.
   Add an intake. Choose a workspace and item type, save the intake, then
   enable the channel and save changes. Use the displayed address in the
   example below. For automatic receipts, enable Notification Mail first
   and select the confirmation option on the intake.
3. From the repository root, run this example in Node. Change the intake
   number if needed. Each invocation sends a new Message-ID.

```sh
node --input-type=module -e '
const from = "sender@example.invalid", to = "intake-1@inbound.example.invalid";
const endpoint = new URL("http://127.0.0.1:8789/cdn-cgi/local/email");
endpoint.search = new URLSearchParams({ from, to });
const body = [
  "From: " + from, "To: " + to,
  "Message-ID: <" + crypto.randomUUID() + "@example.invalid>",
  "Subject: Sample request", "", "A message for the team.", ""
].join("\r\n");
const result = await fetch(endpoint, { method: "POST", body });
console.log(result.status, await result.text());
'
```

The Worker passes the raw message to the installation through its private
email handler. It uses the normal intake, MIME parser, customer, reply and
attachment logic. Inspect the channel email log and workspace board.
An intake's confirmation and staff replies carry its address in `Reply-To`.
To exercise a follow-up, send to that address with the same sender, a new
`Message-ID` and `In-Reply-To` set to the captured outbound `Message-ID`.
Disabled or unknown intakes, missing senders or Message-IDs and messages
above 20 MiB are rejected. Rate limits apply to new requests. This push
delivery has no mailbox, historical import, read marker or requeue cursor.
The simulator cannot authenticate the claimed sender. Keep it isolated.

### Try the Raw Markdown editor

Build the [included editor](../../plugin-src/markdown-raw-editor/README.md)
with its `build.sh` and use plugin administration to upload the resulting
zip. Open an item description for editing and choose **Raw Markdown**.
Windshift still saves through the usual item endpoint. Only install code you
trust. The packaged editor has a frontend and a minimal Wasm entry point.
It does not establish compatibility with every plugin or host function.

### Health checks

Health checks are available at [/healthz](http://127.0.0.1:8787/healthz)
and [/readyz](http://127.0.0.1:8787/readyz). The latter checks the D1
binding. Check its attachment status too.

### Local data and credentials

- No Cloudflare login, remote resources, container engine or native HTTP
  server is needed. The placeholder D1 identifier addresses local state.
  The launcher runs [Cloudflare CLI](https://developers.cloudflare.com/cf/projects/)
  migrations with `--local` and disables remote bindings in
  [Miniflare](https://developers.cloudflare.com/workers/testing/miniflare/).
- The launcher generates a random session key per local installation.
  There is no default password, pre-created account or login bypass.
  Preserve the local key with the database when restarting.
- Keep `.cloudflare/`, `.dev.vars*`, `.env*`, compiled modules, local test
  profiles and private exports out of Git. Treat the entire state directory
  as sensitive, including the R2 objects. Never publish it or expose a local
  setup wizard to a network.
- [board.sql](board.sql) seeds only the sample workspace, collection and
  five cards. [runtime.sql](runtime.sql) lets an older sample with no
  users complete setup and adds a revision guard. [webhooks.sql](webhooks.sql)
  adds private storage for pending webhooks. [board-link.sql](board-link.sql) adds
  the editor link to the original sample description on installations
  with no users. It runs only in sample mode. [uploads.sql](uploads.sql)
  adds the upload journal and two indexes for finding file references.
  Migrations apply once by filename. Replacing the generated baseline
  does not update an existing database. At startup the [D1 adapter](../../internal/database/d1_js.go)
  checks Windshift's migration catalog and checksums. It can apply the two
  permission set migrations to earlier local installs. A missing migration
  without a reviewed D1 path stops startup. Preserve the state directory.
  Use `--fresh` to try the newer baseline in a separate installation.

## What runs where

```text
Browser on loopback
    ├── Workers Static Assets        Svelte build, fonts and embedded forms
    └── Worker                       validates the local origin
          └── Installation           one Durable Object per installation
                └── workers-go       the real Go router and services in Wasm
                      ├── DATABASE     private Worker for D1 reads and writes
                      ├── RUNTIME_DATA private R2 build data in compact mode
                      ├── ATTACHMENTS  R2 objects
                      ├── IMPORTS      staged CSVs and private upload drafts
                      ├── PLUGINS      private R2 plugin archives
                      ├── WEBHOOKS     Queues for pending webhook IDs
                      ├── MODELS       private Worker for HTTPS model calls
                      └── EMAIL        local Email Service capture
```

- [build.mjs](build.mjs) invokes the standard Go compiler and
  [syumai/workers-go](https://github.com/syumai/workers-go). The Worker
  embeds `index.html` for Windshift's bootstrap and CSP nonce handling.
  Static Assets serves the remaining files. The build stages the two
  public OpenAPI documents with the frontend and links the v2 digest
  into Go. The API router still handles authentication, cache validation,
  v1 deprecation headers and both v2 mounts. The private Agent Studio
  contract remains in Go. There is no application proxy.
  The native [schema generator](schema/main.go) runs only before serving
  requests. It creates a fresh in-memory SQLite installation, validates the
  schema checkpoint and exports DDL, indexes, defaults and triggers to D1.
  It does not open an operator's database.
- The optional [compact build](compact.mjs) disables inlining in the
  application module and uses Binaryen to optimize its code. It extracts
  the initial memory image from section 11 of the Go module before
  optimization. The build rejects Wasm start functions, data counts
  and unexpected changes to the initial memory layout. All executable
  Wasm stays in the precompiled modules. The launcher seeds a dedicated
  local R2 bucket with the compressed data at `go/<sha256>`. The Worker
  verifies the size and SHA-256 against the build before streaming the
  expanded image into linear memory, before Go runs. Missing or corrupted
  data prevents startup. The bucket is separate from Static Assets, user
  files and imports. Keep its object with the corresponding Worker version.
- [worker/main_js.go](worker/main_js.go) calls
  [server.NewWithBindings and StartEmbedded](../../internal/server/server.go) so the existing
  middleware, permissions, HTTP endpoints, domain events and background
  services run unchanged at the request boundary. Native Windshift retains
  its SQLite, PostgreSQL and S3 constructors. The Worker uses bound storage
  and embeds Go's time-zone data for regional worklogs and SLA calendars.
- [index.mjs](index.mjs) keeps one Go instance in a Durable Object so the
  local installation shares a writer, caches, subscriptions and running
  jobs. The object does not hold a second persistent application database.
  Its [lifetime](https://developers.cloudflare.com/durable-objects/concepts/durable-object-lifecycle/)
  can end. Durable work must survive a fresh instance.
- [database-client.mjs](database-client.mjs) presents the workers-go
  prepared statement interface over [private RPC](https://developers.cloudflare.com/durable-objects/api/stub/).
  [database.mjs](database.mjs) gives each Go database pool its own
  Durable Object in a separate Worker. That keeps the SQLite transaction
  preview out of the main Go isolate. D1 holds the committed data. The
  database Worker receives only D1, without public routes, secrets, R2
  or outbound HTTP. The main Worker also binds the same D1 database for
  webhook delivery records.
- [workers-go.mjs](workers-go.mjs) prepares a private build copy of the
  pinned module. The small adapters handle request cancellation, promise
  callback release, SQLite column types, R2 streaming and paginated lists.
  The module cache stays untouched. Review these adapters at every version
  change. The build also precompiles SQLite's callback modules so workerd
  does not need runtime Wasm compilation.
- [models.mjs](models.mjs) starts a separate Go runtime on the first model
  request. A [Durable Object stub](https://developers.cloudflare.com/durable-objects/api/stub/)
  carries the request and any cancellation in order. Each call supplies
  its own configuration, credentials and conversation over this private
  binding. The model Worker receives the same HTTPS allowlist. It has no
  public entry point, database, bucket or Windshift session key. The
  [adapter](../../internal/llm/model_binding_js.go) preserves provider
  responses, usage, tool calls and retry handling. Windshift executes
  the tools and applies user permissions in the main Worker.
- The standard Go build keeps the upstream model SDK. The Worker build
  prepares a private copy of `charm.land/fantasy` at the pinned version.
  It omits the unused Bedrock and Vertex transports and credential discovery.
  The SDK clients for Anthropic, Chat Completions and Responses still run in
  Go. Review the build-time edits when updating the dependency.
- The Worker build of Sobek yields to the event loop after each 32,768
  interpreter steps. This lets Go deliver context timeouts even when an
  action or workflow rule does no I/O. [Workers timers](https://developers.cloudflare.com/workers/runtime-apis/performance/)
  differ from a native clock. A slow built-in function or a large allocation
  still poses a risk. Trust script authors or deny `server_scripts` in
  the operator policy.
- [R2](https://developers.cloudflare.com/r2/api/workers/workers-api-reference/)
  stores attachment bodies under the existing Windshift metadata and access
  rules. S3 and R2 share the seekable range reader. Large item and page
  uploads on v1 and v2 use a [multipart reader](../../internal/restapi/attachment_js.go).
  Above 256 KiB, the Worker uses [R2 multipart uploads](https://developers.cloudflare.com/r2/objects/multipart-objects/)
  to stage the file in `IMPORTS` using 5 MiB parts. After Windshift has
  checked permissions, size, extension and content, the Worker streams
  the object to `ATTACHMENTS`. For large JSON uploads, a [build overlay](build.mjs)
  pairs the pinned Go toolchain's byte scanner with a [streaming reader](document.go.tmpl).
  This keeps a single large token out of the Go heap. Check this adapter
  against `encoding/json.Valid` on toolchain upgrades.
  Quota enforcement can require the stream to pass through Go.
  The handler removes the temporary copy on exit. Startup removes any
  remaining objects with both the staging prefix and private marker.
- The [upload service](../../internal/services/attachment_upload.go)
  reserves new object keys in D1 and writes the reservation ID into R2
  metadata. Only an active reservation can link an upload to a new
  attachment. When a reply is lost, Windshift checks the object size and
  reservation or reads back the committed row. On restart the installation
  claims abandoned reservations before accepting requests. It removes
  only marked, generated keys without any attachment or preview reference.
  Malformed records stay in `windshift_uploads` for inspection. This
  covers item and page uploads, branding, avatars, tests, incoming mail
  and Jira imports. The journal protects publication of the file and
  metadata. Follow-up updates such as changing an avatar URL, deleting
  an attachment and other cross-service changes can require reconciliation.
- CSV previews use [temporary files](https://developers.cloudflare.com/workers/runtime-apis/nodejs/fs/).
  Pending CSVs then go to `IMPORTS` until the job removes them. Unknown-size
  writes and temporary files can still consume substantial memory.
- An [archive store](../../internal/plugins/archives.go) preserves validated
  plugin directories, including retained licenses, before switching the
  running plugin. They are repacked into a dedicated R2 bucket with a 34 MiB
  compressed limit. On startup the manager loads registered names from D1,
  revalidates packages and applies the enabled flags. Unregistered objects
  are ignored. R2 and registry updates are separate operations. An interrupted
  change can require reconciliation. Native installations use the existing
  plugin directories.
- Live views use Windshift's server-sent events. The Wasm build sends a
  shorter heartbeat to release subscriptions when workerd observes a
  disconnected client on a subsequent write. Native timing is unchanged.
- Automatic [webhooks](../../internal/webhook/queue.go) with a matching
  subscription are persisted in D1 before dispatch. The pending record
  includes the event, item and workspace IDs and a fingerprint of each
  matching destination. Deletes include the original item snapshot.
  [Cloudflare Queues](https://developers.cloudflare.com/queues/configuration/local-development/)
  carries only the record ID. The same Go workers recheck subscriptions,
  destinations and workspace scope before delivery. Changing a destination
  or adding a subscriber does not give it earlier events. The local native
  server retains its in-memory queue. Manual delivery is unchanged.
  A [retry alarm](https://developers.cloudflare.com/durable-objects/api/alarms/)
  and startup recovery republish pending keys. Concurrent duplicates share
  the same delivery attempt. A failed acknowledgement retries deletion
  while the object survives. As with other
  [at-least-once delivery](https://developers.cloudflare.com/queues/reference/delivery-guarantees/),
  a restart after the receiver accepts a request can cause a duplicate.
  Receivers can deduplicate on `X-Webhook-Delivery-ID`, which is stable
  for the pending event and channel. Keep validating Windshift's payload
  signature. The change and the pending record are still separate writes.
  Original retry limits and terminal delivery failures still apply.
- The optional `email()` entry point uses the same installation as `fetch()`.
  Only explicitly enabled intakes can route messages to workspaces. Native
  installs keep their SMTP and mailbox transports. The embedded app uses
  the standard operator policy to mark LDAP unavailable. The S3 SDK,
  PostgreSQL driver, SSH middleware, LDAP client and IMAP transport are
  left out of the Worker build. The mail parser and HTTP OAuth flows
  remain available.
- A [scheduled event](https://developers.cloudflare.com/workers/runtime-apis/handlers/scheduled/)
  runs Windshift's email outbox once per minute after setup. The local
  launcher supplies the clock and invokes the private Miniflare event.
  A completed tick is recorded in Durable Object storage. Concurrent
  notifications share the pending run. On native installations the same
  mail scheduler uses its original timer. Other Go schedulers continue to
  run while the installation is active. Their timers cannot guarantee
  execution through an eviction or outage.
- The simulator has **no outbound integration services by default**.
  A local harness importing `createSimulator` from [local.mjs](local.mjs)
  can supply `services`, a map from exact HTTPS hosts to in-process Fetch
  handlers. Use Miniflare's `Response` for replies. Go checks the host
  before sending a request and handles redirects. Miniflare routes each
  outbound request to a matching handler or denies it. These services cannot
  be combined with `--allow-https`. The native server continues to use its
  normal DNS and dialing policy. Entering a provider URL in the UI alone
  will not connect this local server to that provider.

### How writes work

The [workers-go D1 driver](https://workers-go.syumai.dev/cloudflare/) exposes
prepared queries. D1 provides [atomic batches](https://developers.cloudflare.com/d1/worker-api/d1-database/).
Many Windshift repositories expect an interactive transaction with reads
between writes, generated IDs, savepoints and post-commit effects.

1. The [Go connector](worker/driver_js.go) uses a reader pool and a
   single writer. Committed reads run on D1. The connector serializes
   commits against read transactions. SQLite declaration metadata preserves
   timestamps, date aliases and explicit text casts. Each successful
   transaction statement returns a new random step ID for the next RPC.
   A stale step after an eviction or missing reply fails. A fresh writer
   rolls back any abandoned preview. The client never retries a write
   automatically. If the commit reply was lost, check D1 before retrying.
2. [transactions.mjs](transactions.mjs) initially loads only the schema
   into an in-memory SQLite Wasm database. Until a transaction needs a
   preview, ordinary single-statement writes run directly on D1. A single
   batch executes the write, captures the SQLite counters and advances
   the revision. The first interactive transaction builds a
   [preview](snapshot.mjs) with small tables and sequence counters. For
   tables with 512 or more rows, an [SQLite authorizer](https://sqlite.org/c3ref/set_authorizer.html)
   identifies dependencies during statement preparation. The adapter loads
   those tables in pages of 512 rows, including original row IDs and gaps.
   It rebuilds the search index when items load. Simple appends to history,
   the change log, comments, audit records and webhook delivery history
   can use the original sequence counters. Later reads merge earlier rows with pending changes. A rollback
   or savepoint also rolls back any tables loaded since it began.
3. Once the preview is loaded, commit replays the SQL and bound parameters
   in one D1 batch. A revision
   check rejects competing writers. Additional checks compare affected
   rows and generated IDs. A failed check rolls back the D1 batch and
   discards the scratch copy. Acknowledgment and transaction effects follow
   successful commit.
4. History and translation inserts are batched. Long parameter lists and
   repeated row templates use bound JSON in D1. Queue counts are split
   at D1's compound SELECT limit.
5. D1 caps `LIKE` and `GLOB` patterns at 50 bytes. If D1 rejects a read for
   this reason, the adapter runs the read on the committed SQLite copy.
   It loads a separate snapshot if a writer is active, tables are deferred
   or the revision has changed. Page moves and archives compare literal path prefixes so deep
   subtrees also work in D1 write batches.

For a large `items` table, [item-rows.mjs](item-rows.mjs) can load just
the records needed for a known statement. The preview checks the available
unique keys, collations and self-references. It reads potential conflicts
for new item numbers, ranks and incident IDs, along with referenced items.
The original SQL still runs in both engines. Before the first pending item
write, the adapter can read the last rank and workspace counter from D1.
For a drag or block move, the preview checks the moved IDs and neighbors
and looks up collisions for all proposed ranks across workspaces. Deleting
an item, changing other unique keys or accessing an unrecognized range
loads the remaining rows. Already loaded rows retain uncommitted edits.
A changed schema or an unknown trigger can also force a full load.
When SQLite allocates a new user or workspace ID, existing rows cannot
reference it. For these plain inserts the authorizer uses the foreign key
declarations to skip checks for pre-existing children. The parent and its
constraints still load. Explicit IDs, subqueries, trigger reads and deletes
still load their dependencies. The Worker skips the native
cache's speculative startup reads for 500 items. It resolves them on
demand. Item queries reserve space for the expected page to reduce Go
heap growth during board loads.

The frontend still requests up to 1,000 unfinished cards at once. The
Worker runs two item list or public board reads concurrently. Other list
requests wait for a slot. Edits, live events and sign-in do not take
these slots. For reads with at least 64 rows, the database Worker can
send each row of finite numbers, strings and nulls in one JSON array.
The [driver adapter](columns.go.tmpl) restores the same numeric types.
Column names and declaration metadata remain separate so Go can still
parse dates. Rows with binary values retain their original representation.
The HTTP response stream hands each fresh Go buffer to workerd as a byte
stream. Fixed-size responses still declare their length. See the
[concurrency checks](VERIFICATION.md#concurrent-reads-and-disconnects) for
memory estimates and a limitation on cancellation before headers arrive.

The Worker supplies Windshift's cache manager with a 12 MiB budget.
Five byte caches each start with one 64 KiB queue and grow as needed.
The item and permission caches use their existing entry count estimates.
The Go runtime's 40 MiB soft target excludes the initial module data
and JS allocations. These settings reduce the cost of starting a small
installation. Neither the Go target nor the cache estimates enforce a
hard isolate limit. The native server keeps its existing memory policy.

**This bridge is for local compatibility.** The preview can still copy entire
tables, runs writes twice and assumes all writers participate in the revision protocol.
Matching row counts and IDs cannot prove that nondeterministic expressions,
time-based defaults or trigger output are identical. Do not edit a live
database with an external SQL writer. A production implementation needs
bounded queries, explicit consistency rules and per-operation atomic writes.

## Local evidence

Playwright used isolated native and Worker installations with separate
databases. No external accounts or production data were used.

| What was checked | Result |
| --- | --- |
| [Route comparison](VERIFICATION.md#other-http-routes) | 2,244 successful operations on both targets, nine redirects and one shared SCIM limitation. 16 protocol-specific cases excluded. |
| [User workflows](VERIFICATION.md#workflows) | Setup, accounts, access controls, board edits, attachments, email, jobs, integrations and failure recovery. 318 checks on database behavior. |
| [Attachments](VERIFICATION.md#attachment-uploads-and-recovery) | 27 multipart cases on both builds. 50 MiB upload and download, byte ranges, malformed JSON, lost replies and recovery after interrupted writes. |
| [Migration rehearsal](VERIFICATION.md#moving-an-installation-and-rolling-back) | Data and files moved from native to D1 and R2, changed in the Worker and reopened on native Windshift. |
| [Large databases and boards](VERIFICATION.md#larger-d1-installations) | An archive with 100,000 items, an active board with 5,006 cards, eight concurrent accounts and a comparison of the native 10,000 count limit. |

The [full results](VERIFICATION.md) explain the fixtures and limitations.
A matching successful request covers one input and identity. External
providers were simulated and the private regression suites were unavailable.

## Hosted limits

[Cloudflare's Workers limits](https://developers.cloudflare.com/workers/platform/limits/#worker-size)
include **64 MiB uncompressed per Worker**, 128 MB across JS and Wasm per
isolate and one second for global initialization. The compact build passes
the local size check on all three Workers. A hosted release still needs
validation.

| Local module set | Uncompressed MiB | Estimated gzip MiB | Initial Wasm memory MiB | Local startup sample |
| --- | ---: | ---: | ---: | ---: |
| Standard application | 124.91 | 25.48 | 56.125 | — |
| **Compact application** | **55.82** | 13.16 | 56.625 | 49.0 ms |
| Private model Worker | 46.44 | 8.29 | 23.1875 | 37.4 ms |
| Private database Worker | 1.55 | 0.59 | 8 | 12.2 ms |

The first two rows are alternative builds of the same application. The
original all-in-one build measured 227.46 MiB. Moving the model SDK out
reduced it to 135.82 MiB. Moving the public API documents into Static
Assets, excluding native drivers and isolating the SQLite preview reduced
it further. Only the compact build uses a separate **8.36 MiB** private
R2 object containing the initial memory data.

- The table counts the actual JS and Wasm modules in the simulator. The
  gzip estimate uses Node zlib level 6. The limit applies before compression.
  The minimum Wasm allocation excludes JS, Go heap growth and other objects.
  [Local CPU profiles](profile.mjs) measured active samples during global
  initialization. Starting Go, retrieving the data from R2 and initializing
  Windshift on the first request are separate from this check. They can
  take more than a second locally. The [runtime observations](VERIFICATION.md#larger-d1-installations)
  are estimates. Local profiling cannot certify hosted CPU, memory, upload
  acceptance or performance under concurrent load.
- A cold readiness check prepared 273 D1 statements, including the initial
  snapshot and startup jobs. This fell from 3,207 after batching translations
  and skipping empty tables. Instrumenting the local binding counted 135
  actual D1 calls, including 37 batches. The next readiness check used one
  call. One sample item creation used 30 calls, a detail read three or four and a
  comment 18. These counts include work performed by concurrent services.
  Billing, network latency and CPU require separate measurements.
  [D1 limits](https://developers.cloudflare.com/d1/platform/limits/)
  include 100 bound variables, 100 result columns, five compound SELECTs,
  100 KB of SQL and a 2 MB row. The 10 GB paid database ceiling also
  requires a capacity review. A large transaction can exceed hosted
  budgets even when workerd accepts it locally.
- Worker lifetime, restricted networking and transient files differ from
  an always-running host. Long-lived schedulers, arbitrary native
  executables and disk-installed plugins cannot be assumed to work.
  Integrations requiring external accounts, mail delivery, AI providers,
  runners and third-party SSO have no end-to-end certification here.
  The local origin guard, loopback client address and secret provisioning
  are intentionally scoped to this simulator.

### Earlier experiments with smaller Go services

These alternatives measured how much code each feature needs. They used
independent test builds before the compact application became available.
The simulator uses the original router for all Windshift HTTP operations.

Local size probes compiled with `GOOS=js GOARCH=wasm`, `-trimpath` and
`-ldflags="-s -w"` measured the effect of linking progressively more
Windshift code. The numbers below cover the Go module alone. The gzip
column uses Node's zlib at level 6. Each build still needs its JS and
SQLite modules, and the host must measure the final bundle and runtime.

| Code linked in a probe | Wasm MiB | gzip MiB | Minimum linear memory MiB |
| --- | ---: | ---: | ---: |
| workers-go, net/http and the D1 connector | 9.33 | 2.52 | 5.6875 |
| Add `ItemRepository.FindByID` | 10.08 | 2.71 | 8.0625 |
| Add session and API token validation | 10.54 | 2.83 | 8.3125 |
| Add `HasWorkspacePermission` from `internal/services` | 38.91 | 8.36 | 21.375 |
| Link the item application service and a small test router | 45.01 | 9.66 | 23.5625 |
| Use the v2 item routes and authentication middleware | 52.44 | 11.60 | 26.875 |

Separating model calls and creating the field validator on first use changed
the result. Previously the permission build measured 85.82 MiB. Isolating
just the permission implementation had brought it down to 20.01 MiB.

That earlier isolated build used the four `permission_*.go` files and the existing
`workspaceSupportsActions` and `placeholders` helpers in a temporary
package. A separate 20.03 MiB read-access probe reused that code and a
disposable installation from the full server. Playwright checked anonymous
denial, an admin cookie, a member cookie, a restricted item, two token
scopes and a missing item. It returned status codes only. This experiment
did not replace any Windshift endpoints. Loading only declarations for
ordinary reads reduced its cold anonymous check from 338 to three D1
prepares. The seven checks reached 15.75 MiB of Go and 8 MiB of SQLite
linear memory. The full app still writes during startup.

### Can a smaller Worker write directly to D1?

Yes for a narrow case. A second local experiment linked the token manager,
isolated permission code and the real `ItemRepository` watch, unwatch and
count methods. The Go module was **19.78 MiB**. The whole Worker was
**21.33 MiB uncompressed**. A test guard made any attempt to load a database
snapshot fail. The 12 requests reached 16.25 MiB of Go memory and 8 MiB of
SQLite memory. They did not measure all JavaScript allocations or hosted CPU.

Playwright used two users and tokens from a disposable full installation.
An anonymous write returned 401, a read-only token received 403 and the
member could not access a restricted item. Watch, repeat, unwatch, repeat
and reactivate produced the expected counts. The admin could watch the
restricted item. The full app then reopened the same D1 state, verified
both subscriptions and let the member unsubscribe in the mobile UI.

This temporary entry point took API tokens only. It omitted features such
as cookie authentication, the active-approver fallback and shared cache
invalidation. It demonstrates the size and storage approach, not a
drop-in production endpoint. It is not mounted in the interactive app.

The current permission build fits the size budget without moving source
files. Keep the existing Everyone rules, grants, admin checks and cache
invalidation. A production split must propagate permission revocations
across instances and keep related writes and authorization decisions
consistent.

### Can an item edit fit without copying the database?

A third local build isolated the declarations used by
[`ItemApplicationService`](../../internal/services/item_application_service.go)
for item reads, creation, edits, transitions, watches and history. It reused
the Go session, token, permission, validation, workflow and event code.
With a small test router the Go module was **38.79 MiB**, or about
**40.35 MiB** for the Worker including a prototype D1 command adapter.
It passed the edit checks with the normal transaction bridge first.

In the second run the adapter failed on any attempt to load the database
snapshot. It recognized only the SQL used by the selected commands. It
read the revision, item, relevant sequence counters and event stream from
D1. A single batch guarded the revision, applied the writes and checked
the expected row counts, generated IDs and stream sequence. The sample
creation and edit batches each used nine statements, the transition 11.
Additional reads for authorization, validation and rendering still apply.

With **10,006 items**, 21 Playwright requests reached 31 MiB Go and 8 MiB
SQLite linear memory. Tests covered cookies, API tokens, a private item,
cross-origin denial, creation, edits, an invalid parent, workflow rules
and concurrent title and priority edits. A simulated revision race and a
failed event insert both rolled back. The tests checked the item, history,
counters, event sequence and search index. The successful operations left
five ordered events. The full application reopened the board with the
correct title and status and completed a further transition.

This measures a possible package boundary. The temporary build used
selected declarations and a test HTTP adapter. It did not include all
middleware, approvals, consumers, notifications or automation. SQL shape
matching is too brittle for production. Define explicit commands with the
same checks and cover retries and permission changes before switching a
route. The test routers are absent from the interactive simulator.

### Can the real v2 router fit?

For eight item operations, yes. Two later experiments repeated the 21
checks against the same 10,006-item scenario, including the two injected
storage failures. Both linked the existing `internal/services` package
directly. No declarations needed to be copied into a smaller Go package.

| Isolated Worker | All modules MiB | Peak observed Go MiB | SQLite MiB |
| --- | ---: | ---: | ---: |
| Small test router | 46.59 | 33.5 | 8 |
| Windshift v2 router | 54.02 | 37.5 | 8 |

A build overlay selected create, read, edit, transition, history and the
three watch operations from [the actual item routes](../../internal/restapi/v2/items.go).
It used the same session and REST dispatch, browser and bearer authentication,
CSRF validation, concurrency limit and audit middleware as the v2 app. A
read-only token received 403. Attempts to read or change a private item by
a member received 404. Both injected database failures returned 500. The
failed changes were absent from the item, search, history and event log.
Concurrent edits survived and the full app reopened the changed card.

These measurements include instrumentation and the experimental command
adapter. They exclude the browser assets served separately. The test did
not run the full installation lifecycle, every service dependency, global
middleware, approvals or side-effect consumers in the smaller Worker.
The regular simulator continues to run all routes in its main Worker.

### Can the UI use a second Worker?

An isolated two-Worker run used a private
[service binding](https://developers.cloudflare.com/workers/runtime-apis/bindings/service-bindings/)
to hand the authenticated browser PATCH from the existing Go v2 handler to
the smaller item service. Both Workers used the same local D1 database.
The service rechecked the session and actor, cleared cached permissions
and guarded the command with the revision from before authorization.
Playwright changed a title in the Svelte board. A comment went through the
full server and both changes survived reload.

The test paused another user's edit just before the D1 batch. An admin
revoked edit access through the main Worker. The pending edit returned
409, the next attempt returned 404 and neither appeared in the history
or the event stream. Regranting the role allowed the edit. Signing out
blocked another change. This is a deliberately conservative experiment.
An unrelated revision can also cause a conflict, resetting caches per
request costs extra reads. This experiment used the earlier oversized
application build.

## Plan for production

1. **Establish a native reference.** Run the private Go and Playwright suites
   against both builds. Inventory every route, supported integration,
   role, scheduled task and CLI or protocol surface. Give each an owner,
   expected behavior and a reproducible check. Include rollback, expiry,
   competing edits and interrupted jobs. Keep parity open until every gap
   is resolved or the operator explicitly changes scope.
2. **Validate the compact build.** Keep the shared router and frontend.
   Pin and verify the Go and Binaryen toolchains. Publish the versioned
   initialization object to a private bucket before switching code.
   Retain earlier objects for rollback. Verify signed releases, isolate
   eviction, RPC failures, cold start and representative concurrent load.
   Measure the CPU, D1 and RPC costs on a staging account. If a service
   still exceeds a limit, isolate the costly dependency behind
   [service bindings](https://developers.cloudflare.com/workers/runtime-apis/bindings/service-bindings/)
   as with the private model runtime. Reuse Go validation and business logic.
   Reject any candidate exceeding the upload, startup, CPU or memory budget
   under concurrent load. No Worker Containers are part of this plan.
3. **Replace the database snapshot.** Start with item creation, status
   changes, role assignment and session invalidation. Bind the expected
   version, update with predicates, validate affected rows and persist
   history plus an event outbox in the same D1 batch. Return stable results
   for retried commands. Keep the interactive path in local testing until
   an equivalent bounded command passes concurrency and failure tests.
4. **Make background work durable.** Move the remaining periodic triggers to
   [scheduled handlers](https://developers.cloudflare.com/workers/configuration/cron-triggers/)
   and bounded jobs to [Queues](https://developers.cloudflare.com/queues/).
   Persist leases, progress and idempotency keys. Write the pending webhook
   record in the same transaction as the business change. Preserve
   delivery IDs across recovery and track each recipient separately.
   Test redelivery, eviction, restart, cancellations, file cleanup and missing
   objects. Keep the HTTP scope explicit. Use managed service bindings for
   delivery and storage and measure each integration under real quotas.
5. **Rehearse a data migration.** Freeze an audited schema baseline and
   append D1 migrations. Import a sanitized copy, preserve IDs and sequences,
   validate [foreign keys](https://developers.cloudflare.com/d1/sql-api/foreign-keys/),
   rebuild FTS, compare permissions, and reconcile R2 object sizes and
   checksums. Repeat at the target data volume. Provision actual origins,
   client IP handling, account bindings and secrets outside source control.
6. **Gate cutover.** Only after the size, behavior and recovery checks pass,
   run an authorized staging trial. Quiesce writes, reconcile the final
   delta, verify session and access policy, switch traffic and monitor
   failures. Keep a native snapshot and an auditable change log. Before
   rollback after new writes, stop traffic and reconcile the D1 and R2
   deltas with the native installation.

**Decision today** — use the local simulator for development and comparison.
Keep production on a supported Windshift installation while the hosted
constraints and feature gaps remain.
