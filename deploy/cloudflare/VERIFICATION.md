# Local verification of Windshift on Workers

[Run the simulator](README.md#run-locally) ·
[Hosted limits](README.md#hosted-limits) ·
[Production plan](README.md#plan-for-production)

- [REST v2 method counts](#rest-comparison)
- [Other HTTP routes](#other-http-routes)
- [User workflows and integration checks](#workflows)
- [Attachment uploads and recovery](#attachment-uploads-and-recovery)
- [Migration and rollback](#moving-an-installation-and-rolling-back)
- [Large databases and boards](#larger-d1-installations)
- [Concurrent reads and disconnects](#concurrent-reads-and-disconnects)

Playwright with Chrome exercised the simulator over HTTP on isolated state.
A native Windshift build on another loopback port supplied the comparison.
The checks used disposable users, ephemeral credentials and generated content.
The project's [private test checkout](../../BUILD.md) was unavailable.
The comparisons used a mix of Playwright browser interactions and its
API request client. Some native checks used a test HTTPS transport and
inbound email fixtures. All simulated providers ran locally. A successful
request checks the selected input and identity only. The counts below
include shared operations under different authentication schemes.

## REST comparison

The [OpenAPI document](../../api/openapi-v2.json) defines 395 paths. Counting
each HTTP method separately gives the following coverage. Each operation
needed a successful response on both installations to count.

| Method | Documented | Exercised successfully |
| --- | ---: | ---: |
| GET | 273 | 273 |
| POST | 145 | 145 |
| PATCH | 58 | 58 |
| PUT | 27 | 27 |
| DELETE | 74 | 74 |
| **Total** | **577** | **577** |

The comparison used Playwright request contexts and scoped Windshift tokens.
It populated related records before exercising reads, including a synthetic
historical agent run. All 273 reads returned 200. The other 332 requests
included repeated operations, negative cases and integration scenarios.
The comparison checked statuses, response categories and the counts and
types of fields in decoded payloads. It excluded sensitive fields from
the recursive comparison. Dates, elapsed times, ranks, request IDs, upload
names, cursors and provider URLs can vary across installs. Coverage does
not imply identical response bytes or that every role, input and failure
mode was tested.

The Worker reports LDAP in the operator policy's deny list. This was the
only difference in field counts and types in the v2 comparison with
an unrestricted native server.

300 of the 304 non-GET operations succeeded without configuring source
control or a runner. The remaining four also succeeded after the local
checks supplied a Gitea-compatible service and enabled a test runner pool.
Branch creation, opening a pull request, creating and attaching releases,
and retrying a run all went through Windshift's application code. There
was no external repository, agent execution or provider account.

## Other HTTP routes

Separate instrumented builds recorded matching Go HTTP route registrations
on loopback with MCP and the agent harness enabled. This checks route
presence only. For example, REST v2 dispatches many operations through
the same route prefix.

- Playwright compared response status and media type on **492 additional
  GETs**. These covered 346 browser API routes, 140 REST v1 reads and six
  discovery, metrics and health endpoints. All matched. This includes
  redirects, denials and missing records. The unconfigured AI planner
  returned 503 on both. LDAP was excluded. The browser feature response
  describes the email binding, and scheduler diagnostics reflect the
  absence of mailbox polling. Of 349 successful JSON responses compared
  by field path and type, `/api/features` and `/api/shell-bootstrap` added
  `mail_binding`. Neither build lost any other field path in that sample.
  Both processed ten automation events, and the work log reported the
  same duration and Unix timestamp units. Instance keys, generated IDs,
  storage backend, pool, audit times and fractional ranks can differ.
- For **REST v1**, 138 reads succeeded with an administrative API token.
  The two agent-skill reads correctly returned 404 to that caller. Both
  succeeded using a test runner's active grant. An unassigned skill was
  still inaccessible. The 126 other operations (51 POST, 37 PUT, one PATCH
  and 37 DELETE) each had a successful case on both builds. The timer test
  waited a full minute before booking. The CSV check read the imported
  asset back and verified a partial import with one invalid record.
- Windshift's [v2 registry](../../internal/restapi/v2/router.go) exposes
  **642 operations** under `/api/v2`. Playwright repeated the 577 shared
  operations with session cookies. All 273 GETs returned 200. Each of the
  304 other operations had at least one successful response, with matching
  statuses across 332 requests. The LDAP field was again the only difference
  in response structure. This run used the same test data and local services.
- The other **65 session-only operations** reached the declared success
  responses on both builds. These included 44 operations for
  staff and workspace settings, seven for Jira CSV, two for staff passkey
  login and 12 for customer access and portal boards. The customer tests
  used Cloudflare's local mail capture and a test mail relay in the native
  comparison. The board returned an uploaded image intact and hid a text
  attachment. A customer signed in by email, registered a virtual passkey,
  signed out, signed in to the shared board with that passkey and signed
  out again.
- For older `/api` routes, the comparison used the registered method and
  route template, including wildcard dispatchers. **747 of 747** in scope
  had a matching response on both builds. That includes 343 GET, 216 POST,
  88 PUT, 92 DELETE, seven PATCH and one OPTIONS. Go metrics instrumentation
  on test copies identified the matched routes. One deletion was confirmed
  separately through Playwright with a 204 and a subsequent read.
  There were 738 successful 2xx cases and nine redirects. Out of 763 routes
  the inventory excluded eight LDAP, seven mailbox connection or polling
  operations and one SSH operation. The seven v2 dispatch prefixes were
  counted separately through the v2 registry. The runner's HTTP and secret
  brokers needed explicit grants in a test installation.
- SCIM returned successful responses for 21 routes on both builds. The
  remaining `GET /scim/v2/Me` returned the same unimplemented response.
  In total, across these five inventories, **2,244 cases matched on 2xx**,
  nine on redirects and one on 501. This is a coverage count across
  browser and token authentication, including overlapping operations.

## Workflows

| Area | Observed result |
| --- | --- |
| Bootstrap | The 0.8.5 checkpoint plus migrations produced 336 tables, 683 indexes and 31 triggers. All 1,332 built-in translations matched native Windshift. An instance override survived restart. |
| UI | Playwright completed setup on both the sample and an empty installation. Card creation, title and description edits, comments, user administration, sign-out and a second login worked. At a 390-pixel viewport, the mobile editor saved Unicode text, reloaded it and changed watch status. The public viewer reflected the edits. The empty install returned 404 for the sample board. |
| Live collaboration | A card moved across three columns. Two browser contexts saw the transitions and D1 retained their history. A missing reverse transition was denied until an admin added it. Three streams per round over 40 disconnect rounds left a subsequent write working. |
| Accounts in two browsers | On both builds an administrator created a member, assigned a card and commented during the member's title edit. The member received an assignment notification and replied. Restricting Editor blocked another save from the open editor but allowed reading. Restricting Viewer blocked private reads too. Both restrictions survived restart. The published collection remained public. Regranting Editor restored editing. An administrative sign-out invalidated the member's session. D1 preserved the assignee, title and both comments. |
| Navigation | Playwright exercised 102 navigation targets on each installation. A second run compared 91 populated, mobile, print and guest views. Headings and final URLs matched, with no failed requests, uncaught browser errors or horizontal overflow. A mobile title edit reached a separate signed-in desktop session live and survived reload. |
| Mobile web app | Chrome installed Windshift's service worker, displayed its recovery document offline and reopened the item on reconnect. [Static asset headers](https://developers.cloudflare.com/workers/static-assets/headers/) match native cache rules. Hashed chunks are immutable and a missing chunk returns 404. |
| Approval workflows | Approver refresh, approval, delegation, cancellation and escalation matched. An approved item moved to Done. Cancellation and rejection returned items to Open. |
| Administration | Built-in and archive installations of the helpdesk pack succeeded. Role and scope enforcement remained in effect. Each build provisioned one user across two sign-ins using a locally simulated OpenID Connect provider. The user could see the board and received 403 for user administration. |
| GitHub login | A local OAuth provider checked the PKCE exchange and scopes. Each build created one account for two sign-ins, denied user administration and refused login for an inactive organization membership or an unverified email. |
| SAML | A local identity provider supplied signed assertions. Chrome completed cross-site HTTPS sign-in twice with the same account on each build. Admin access was denied. Both builds rejected callbacks from a different browser, the wrong origin, an unrelated route or the wrong state. The Worker also loaded metadata over a simulated HTTPS service. |
| SCIM | 68 checks matched across both targets, including discovery, user creation, deactivation, reactivation, search, group changes, bulk provisioning, token revocation and directory disconnect. The same signed-in user lost access to a restricted card on each removal and regained it on re-addition. |
| AI chat | An in-process chat service exercised the model configuration test, a two-turn conversation and Windshift’s real item lookup and creation tools. Playwright verified the resulting item and transcript. The synthetic provider key was encrypted in D1. |
| Integrations | MCP listed tools by scope, created an item and rejected a revoked token. A simulated runner registered, claimed work, sent events and reported results. Retries avoided duplicate active runs. Duplicate terminal results returned 409 and a revoked runner received 401. |
| OAuth clients | A client registered dynamically and exercised both consent choices in Chrome. A code with PKCE yielded read access. Edit, code reuse and reuse of a rotated refresh token were denied. The refresh family was revoked on replay. Admin creation, updates, secret rotation and deletion of a confidential client also matched. |
| Web Push | A local HTTPS receiver got encrypted notifications on assignment. Windshift retried a 503 and removed a subscription after 410. An endpoint outside the simulator's service bindings was rejected. Browser delivery through a real provider remains unverified. |
| HTTP services | A delegated workspace action sent its configured header and payload to a local service and followed a same-origin redirect. Redirecting to another origin and requesting a disallowed path both failed. Portal search displayed a simulated Docmost result, filtered an extra field, refused a redirect and rejected an unbound host. The optional outbound Worker rejected seven disallowed requests before network access and passed 271 signed webhooks to a simulated receiver. |
| Webhooks | The local receiver verified 501 signed deliveries from one edit and 500 bulk edits. The native 256-place queue rejected 236 events during that burst. The Worker persisted all 501 before a forced restart. Repeated queue messages and 12 simulated acknowledgement failures produced no duplicates in that run. An alarm recovered seven events after queue submission failed. |
| Webhook recovery | With one request interrupted at the receiver, restart redelivered the same delivery ID. Disabling a channel blocked all 41 pending events. Moving one item blocked delivery to its old workspace. New and rerouted destinations did not receive the earlier edits. Three channels received fresh edits and deletions, with separate, signed payloads. Both updated builds retained delivery history after item deletion. |
| Writes | 54 API scenarios matched in status and selected results, including item history, comments, child deletion, labels, planning, pages, test steps and time tracking. The remaining response differences included timestamps, rank suffixes, cursors and storage descriptors. |
| Work items | 49 checks matched on hierarchies, copying, splitting and merging comments, reactions, labels, diagrams, rank, generated recurrences, type changes, moving across workspaces and bulk deletion. Both builds rejected an incompatible hierarchy change. |
| Knowledge pages | 50 checks matched on a 30-level tree. Moving a subtree, archiving five pages, unarchiving the parent and restoring a revision succeeded. An outdated content hash returned 409. |
| Search | 32 item searches matched, including long Japanese text, emoji, punctuation, item keys and wildcard patterns. |
| Other modules | 54 checks matched on asset inventory, requirements, test plans, test runs and workspace actions. Manual and item-created actions both posted comments and recorded completion. A JavaScript action also read a card and posted a comment through Windshift's script API. Access outside the allowed item API was denied. |
| Script timeouts | Before the interpreter change, a calculation with a 25 ms deadline finished in about one second on the Worker. Both builds now report a failed action and complete the next short script. A timed-out workflow validator left the item unchanged and returned 500 on both targets. A false validator returned 400. A true one let the transition proceed. |
| Access | 43 checks matched, including anonymous denial, wrong-origin rejection, group membership, revoked sessions, deactivation and scoped REST token use and revocation. On localhost a virtual authenticator registered, logged in and was removed. |
| Invitations and customer portal | Playwright followed a captured invitation, set a password, confirmed the link was single-use and signed in as the new user. A portal customer used a magic link, saved and removed a draft, submitted a request, commented and retrieved an R2 attachment. The portal session could not access staff account details. |
| Forms | The standalone page, JavaScript widget and iframe submitted requests. The two embedded cases used a second loopback origin serving UTF-8 HTML. An anonymous upload was readable by staff and inaccessible through the anonymous staff API. The sign-in requirement returned 403 for an anonymous submission and accepted an authenticated submission. Disabling the form returned 404. |
| Cloudflare Email Service | Playwright configured a sender and a new intake through the UI, delivered test mail over HTTP and saw a card on the board. Other checks covered an R2 attachment, duplicate deliveries, automatic mail, disabled routing, invalid intakes and per-sender limits. A reply to a captured confirmation created one comment despite redelivery. A different sender using the same reference opened a separate ticket. |
| Plugins | Installed the bundled Raw Markdown editor. After restart its editor preserved exact Markdown through save and reload. Anonymous asset access returned 401. Reload, disable across restart, re-enable, upgrade and removal worked. The archive was absent after deletion and restart. |
| Accounts and calendars | 40 checks matched on preferences, profile changes, multiple sessions, temporary passwords, resets, removal and worklogs. Six valid time zones produced matching worklog timestamps, including Pacific/Auckland. An unknown zone was rejected. |
| Branding and calendar feeds | Theme activation, public logo projection, avatar updates and theme removal worked. The iCalendar feed included the scheduled time and duration and preserved a long Unicode title across folded lines. Unscheduling removed the entry. Rotation and revocation invalidated the old links. |
| Command-line client | The unmodified `ws` client completed 16 commands on each installation. Playwright saw the edits on both boards. The downloaded attachment matched the uploaded bytes. |
| Concurrency | Eight concurrent creates at a time produced 500 unique workspace numbers. The private board showed 505 items. Bulk labels and priority changes succeeded. All 500 priority changes had history rows. The public viewer retained its normal 500-card cap. |
| Durability | R2 round trips included a file over 8 MiB, range reads, invalid ranges and deletion. A restart preserved a session, edits, comments and a stored attachment. Bundle transfer copied five items and a page. A 120-row CSV survived restart before import and was removed after success. Repeating the start returned the completed job. |
| Jira CSV | After a restart between upload and preview, a Jira Cloud export created a workspace, 17 issues and 17 comments. The import removed its R2 object, a second start returned the same job and a second upload skipped all 17 issues. |
| Recovery | Three forced Durable Object resets in an instrumented build exercised session recovery, file reads, persisted edits, account deactivation and live view reconnection. Before the clock was added, two 215-second idle intervals each led to a new Go startup. Playwright verified both sessions, a byte-for-byte R2 download, a persisted title edit and 401 for a deactivated member after the second restart. |
| Local ownership | A second launcher could not use the active state directory. Separate states ran concurrently. When the first launcher stopped unexpectedly, another process acquired the state and recovered the saved D1 and R2 data. |
| Scheduled work | After a restart with no browser request, the first tick delivered a queued message to local capture. Five simultaneous notifications for one tick and a subsequent replay produced one run and one receipt. Over 315 seconds without visits, the Worker ran five mail checks, eleven plugin checks and two recurrence checks. Playwright created a recurring task on each build. Both generated one new instance without a visit. |
| Shutdown | The application denied anonymous and member attempts with 401 and 403. The administrator stopped the local process twice. The listener closed and the session and saved title survived restart. |
| Operator controls | With a restrictive policy even an admin received 403 on shutdown. The Worker counted 1,003 R2 objects across two pages. Both per-file and total limits returned 413 for excessive uploads. Usage survived restart and deleting an attachment released capacity. Six invalid policies stopped the launcher before it created state. |
| Custom fields | With indexing enabled on an item and asset field, both builds created the two SQLite expression indexes at startup. Disabling one left the other intact. Removing the field cleared both. The session survived three restarts. |
| On-call | 49 checks on each build covered teams, leave, overrides, approval of a shift swap by a second user, escalation policies and incidents. Triggering an incident required a team. Acknowledgement, reversal and resolution worked. |
| Roles and records | 39 checks on each build covered customer records, notifications, custom fields and user erasure. Another 62 covered role and permission changes, screens, configuration transfer and related settings. The permission set editor also passed 37 checks on each build and two extra reference checks on D1. |
| Maintenance | 34 checks on each build included rank migration, settings, purge limits, API token revocation and two synthetic failed events. Replay and skip recorded the operator's reason. Repeating either operation returned 409. |
| Configuration | 18 checks on each build included module settings, a legacy upload, team calendars and migrating three items to another status. Both builds rejected an invalid mapping and applied the new configuration. |
| SLA | 21 checks matched on working hours, metrics, warnings, recalculation and importing a completed Jira cycle. Replacing the import updated the existing calendar, metric and cycle. |
| Customization | 22 checks matched on widgets, personal dashboards, templates and translations. A second account was unable to view a private widget or its data. |
| CLI and desktop sign-in | Only one of two concurrent CLI exchanges succeeded. A non-owner could not delete the agent. Owner deletion immediately invalidated the CLI token while preserving the owner's session. The simulated OIDC provider also exercised the desktop HTTP exchange and account unlinking on both builds. Reusing the desktop code returned 400. |
| Portal reports and pages | 54 Worker checks included manager assignment, fields, report execution, request submission, hub inbox and knowledge pages. A private sibling of a published page returned 404. Revocation hid the report, removed the asset from search and summaries and blocked the detail URL. |
| Portal approvals | A customer submitted an item, reconnected after restart and approved it. Both targets moved the card to Done, attributed the decision to the customer and denied a second approval. |
| Mail recovery | On each build two intakes shared one channel. Four staff replies queued with delivery disabled. A private comment stayed out. The operator discarded by comment and by outbox ID, retried one and discarded the rest. The one message received had the second intake's address. Replying to it updated the original item. |
| HTTPS | Playwright used an isolated browser context with the local certificate exception. It opened the editable board, verified HSTS and Secure and HttpOnly session flags, and exercised registration, sign-in and removal with a virtual passkey. |
| HTTP plugins | A small test Wasm plugin handled GET, POST, PUT, PATCH and DELETE after restart on both builds. Signed-in OPTIONS also returned 200. Anonymous requests received 401. Disabling and deleting the plugin stopped access. |
| Agents | 46 checks on both targets included template editing, runner pool and registration token management, testing and activating a profile, archiving a session and migrating a legacy binding. An outdated edit conflicted. A revoked setup token failed to register. |
| Runner | A running test job made model requests and Git smart-HTTP requests against simulated services. The application denied general HTTP and secret requests by default. Explicit grants in a disposable database fixture let both brokers return synthetic data. The secret response required `no-store`. Access ended with the job. |
| AI operations | Against a local model double, both builds saved and reset a draft, refreshed the model catalog, generated release notes, found a related item, suggested subtasks, created an accepted dependency and generated a validated widget. A separate chat test read the audit transcript. |
| Model binding | Direct tests covered the three SDK protocols, a legacy parameter retry, response continuation, tool calls, cost, error redaction and a disallowed host. Twenty simultaneous requests kept their own synthetic credentials and sessions. Cancellation returned control to the caller and the next request succeeded. Remote work can continue after cancellation. |
| Email providers | Each build created, listed, updated and deleted a provider configuration through the administrative HTTP endpoints. Access by a regular user was denied. No mailbox was connected. |
| Source control | Gitea simulations covered workspace allowlists, personal and workspace OAuth, replay denial, commit, branch and PR links, webhook rotation and repeat issue sync. Both builds verified a simulated GitHub App installation, updated its details and listed repositories. GitHub and GitLab rejected unsigned webhooks and processed each repeated authenticated delivery once. |
| Actions | Both builds changed an asset's status via a manual action, sent a signed webhook on demand, and created, rotated and removed synthetic action credentials at workspace and installation scope. |
| Connected services | Both builds used local HTTPS handlers for Todoist, Notion and Zammad. A task synced in both directions. A page link refreshed and was removed. The ticket workflow created, updated and detached links. After an ambiguous 503, an administrator successfully retried creation. |
| Jira HTTP | A simulated Jira Cloud site returned one project with an issue, comment and file. Both targets imported all three and served identical bytes. The importer rejected cleanup with the wrong workspace count. Confirmed cleanup removed the item and R2 object. Custom workflow graphs and screen layouts were unavailable on that test service. |
| Database | 56 checks covered direct writes, IDs and types, duplicate columns, trigger counts, read-only enforcement, reads during pending writes, long searches, savepoints, foreign keys, FTS, conflicting writers, rollback and recovery. A restart retained gaps in hidden row IDs across three pages. Two tables returning the same numeric ID still received independent checks. |
| Deferred tables | Another 67 checks covered gaps in sequence counters, combining old and new rows, duplicate primary keys, nested savepoint rollback, cascading deletes, subqueries, an interrupted second page, a revision change during import and search consistency. |
| Keyed item reads | 87 checks covered partial item and FTS state, conflicting ranks, workspace moves, foreign keys, savepoints, recovery from stale revisions and falling back on new unique indexes, different collations or unfamiliar triggers. |
| Workspace creation | 20 checks exercised generated IDs, duplicate keys, missing owners, rollback, savepoints, subqueries, trigger reads and cascading deletes with deferred items. |
| User creation | 35 checks covered deleted ID gaps, duplicate emails and usernames, agent ownership, OAuth client constraints, rollback, child records and trigger reads against deferred tables. |
| Card order | 39 checks covered global rank collisions, pending edits, savepoints, workspace and iteration reads, a 500-card move, unexpected SQL and trigger reads, a lost read and a competing writer. |
| Delivery history | 14 checks covered present, missing and deleted item links, rollback, savepoints, foreign keys and reloading history. A delivery insert needed only its referenced item. An unknown range query still loaded the whole table. |
| API documents | 16 checks on each build covered anonymous and authenticated responses, exact document bytes, the v1 successor link, both v2 mounts, matching and stale ETags and private Agent Studio access. |

The side-by-side checks uncovered shared application issues as well.
The comparison above uses the corrected code on both targets. Successful
agent skill deletion now returns success. A disabled coding-agent harness
returns 503, and reusing a repository tag on a different milestone returns
409 without contacting the provider again. Collections created in the
same second sort by descending ID. Test-plan dates accept the SQLite
timestamp formats, and the D1 driver writes the native UTC offset.
The v1 synchronous CSV importer had counted every asset as failed because
it tried to renew a nonexistent job lease. It now writes the asset and
historical event together without a job. Asynchronous jobs still require
a valid lease.
Integration links now bind decimal item IDs as text, matching both database
schemas. Implicit conversion in D1 had stored `3.0` where the application
expected `3`. Deleting an owned agent now uses the existing deactivation
transaction and post-commit cache invalidation. Previously a cached API
token could still be accepted after its agent had been deleted.
The email provider list and workspace source control link now use the
authenticated user from the current middleware. The former stopped denying
administrators, and the latter retained the creator's ID on both targets.
The subtask prompt previously queried a missing hierarchy table. It now
uses the workspace's enabled item types and levels. Five prompt cases on
each build checked child names, disabled types and terminal subtasks.
Verification and resend now handle a missing user avatar. With an unverified
test account on each build, the capture received one link. It verified
the account, and a second use returned 400.
The bundled Raw Markdown text area stays read-only until the host supplies
the document, preventing early keystrokes from being overwritten.
Diagram previews now load bundled fonts even before the editor opens.
The shared loader registers the font faces with an empty canvas export.
Inline SVG previews can use them without the standalone font subsetter,
which Chrome blocked under Windshift's content security policy.

Both installations return 501 for `/scim/v2/Me`. A group PATCH used to
return 200 while ignoring a removal specified only by its path. Both
now accept [a single member selected by value](https://www.rfc-editor.org/rfc/rfc7644.html#section-3.5.2.2)
as well as the existing explicit ID array. Unsupported selectors and
conflicting IDs in the same operation returned 400 and rolled back an
accompanying display name change. A local membership survived the SCIM
removal in a separate D1 check.

The older permission set editor used to return 500 on four operations
because the schema lacked three assignment tables and a reference column.
The [catalog](../../internal/database/migrations.go) now creates the
[template records](../../internal/database/permission_set_migration.go)
and deletion guard on both new and upgraded native installations. The D1
baseline includes them. The previous local schema retained its five items
and an existing template across automatic upgrade and restart. Interrupting
the assignment migration before its marker rolled back all three tables.
The Worker refused a missing baseline and a mismatched checksum. Restoring
the correct marker let startup retry and complete the upgrade.
Role, group and user assignments appeared in the editor. Duplicates and
deleting a referenced set returned 409. A regular user could neither
manage a template nor read a private item after being named in it.
Templates alone grant no access. Use the existing user and group grants
and workspace roles to control actual access.

The initial cross-site SAML form returned 403 at the CSRF middleware.
For HTTPS sign-in the [form check](../../internal/middleware/saml_csrf.go)
binds the provider slug, its exact redirect origin and RelayState to a
short-lived [host-only cookie](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Set-Cookie).
Only the registered assertion consumer can use it. The ordinary session
cookie is unchanged. The [Go handler](../../internal/handlers/sso_saml.go)
still consumes the state and checks the signed assertion against the request
ID. The provider must submit the form from the same HTTPS origin as the
sign-in redirect. Verify that behavior with the intended provider.

## Attachment uploads and recovery

Playwright exercised 27 multipart cases on each build. These covered
v1 and v2 tokens, cookie sessions, item and page attachments, the
256 KiB staging threshold, exact 5 MiB multiples and a thumbnail.
Truncated JSON, a mismatched image type, a blocked extension, an empty
file, missing or malformed parts and too many fields were rejected.
The first of two file parts was retained on both builds. Downloads
matched the original bytes. The Worker checked both buckets and D1
after removal or rejection.

At the default limit, both servers accepted 50 MiB, returned three
valid byte ranges and 416 for an invalid range, and rejected 50 MiB
plus one byte with 413. These earlier comparisons used the same generated
text file, before the smaller cache defaults and split database runtime.
Go memory is the high point of the run including the over-limit request.
SQLite used another 13.875 MiB.

| Worker upload path | 50 MiB upload | Go linear memory |
| --- | ---: | ---: |
| Buffer the multipart form and copy the file | 1,269 ms | 309 MiB |
| Stage in R2 and send through Go | 4,728 ms | 94 MiB |
| Stage in R2 and pass the validated body between buckets | 2,529 ms | 94.5 MiB |

With a 50 MiB JSON object containing one large string, validating the
complete buffer used 148.5 MiB of Go memory. The streaming build used
93.75 MiB at upload and 94 MiB after download. A 50 MiB array used
94.25 MiB. Both builds accepted the array, returned the original bytes
and rejected a malformed final byte with 400. The Worker retained no
staging object, attachment or row for the failed upload. A separate Go
comparison matched the existing check on 499,800 generated inputs,
including Unicode whitespace, duplicate keys and the nesting boundary.

These measurements exclude JS and the storage emulator. They do not
establish a safe hosted upload size. Image decoding uses extra memory and concurrent
uploads share the isolate. Some other file and import routes still buffer.

The following checks used a disposable simulator with faults injected
at the D1 and R2 bindings. The compact application and frontend were
the same ones used for normal requests.

| Interruption | Check on the next request |
| --- | --- |
| After staging 6.2 MB | The temporary upload disappeared. A CSV import, an unmarked object under the staging prefix and a marked object outside it survived. |
| After R2 saved the original or the thumbnail | Recovery removed the unfinished upload. An unrelated object at the exact reserved preview key survived because its marker differed. |
| After D1 saved the row | Recovery left both image and thumbnail intact and cleared the reservation. An earlier download still matched byte for byte. |
| The database reply was lost | A committed upload returned 201 and exactly one row. A delayed insert after failure and cleanup returned zero rows. When the confirmation query failed too, the request returned 500 and both stored objects survived. |
| The storage reply was lost | Small and staged originals and a preview returned success after metadata checks. When the second preview check failed, the original stayed available and the unlinked preview was removed on restart. |
| A batch contained a malformed key | Recovery preserved the unexpected key for inspection and processed all 83 valid reservations across three pages. |

Additional forced restarts after preview storage covered user avatars,
workspace avatars and backgrounds, theme and hub logos, and page images.
Each case cleared its incomplete upload and successfully stored a new
image and thumbnail. Successful email intake and Jira import also
preserved attachments. These tests cover specific failure points.
Operators still need to reconcile ownership links, partially completed
jobs and deletions across services after an interruption.

With a large anonymous multipart request both servers could close an
HTTP/1.1 connection before Chrome read the denial. The Worker now
discards unread multipart data up to 51 MiB and five seconds. Both Chrome
and Playwright's API client received complete 401 replies at all eleven
tested sizes through 12 MiB. Neither bucket acquired any object.

## Moving an installation and rolling back

A disposable rehearsal started with a native installation, two users,
a private workspace, a public board, a comment and an uploaded file.
With the native server stopped, the test copied the application rows to
an empty local D1 database and changed the file's absolute disk path to a
relative R2 key. Only the test instances shared an origin and a randomly
generated session secret. The launcher never imports an existing database.

The test compared every field in **335 ordinary tables** plus 48 sequence
entries before starting the app. It restored sequences after inserting
rows, restored triggers, rebuilt the full-text index and checked foreign
keys. Playwright reopened the board, checked two existing sessions, a new
password login and a scoped API token, and verified that the member still
could not see the private item.

After editing the title and adding a card, comment and attachment on the
Worker, the test stopped it and copied the data back to a separate, fresh
native installation. All fields matched after mapping the object keys back
to paths. Both files passed size and SHA-256 checks. Full-text search
found the edit, the access checks still passed and new IDs advanced
correctly. The original native database remained unchanged. This was a
small offline test. It did not measure production downtime, simultaneous
writes, large datasets, external storage or cross-version upgrades.

## Larger D1 installations

Playwright reopened an installation with a logged-in administrator and
an archive workspace. For each extra item the test inserted three comments,
five history entries and five audit entries. The item triggers also wrote
the change log. It read the original board, created a card, edited another,
checked the D1 title and foreign keys, and added a comment. These are
single local observations. SQLite memory is additional to the Go and JS heaps.

| Extra items and strategy | Rows copied at readiness | Rows copied through comment | SQLite MiB through comment | Cold readiness | First create |
| --- | ---: | ---: | ---: | ---: | ---: |
| 5,000, full copy | 76,814 | 76,814 | 41.81 | 2,175 ms | 35 ms |
| 5,000, deferred | 1,804 | 6,809 | 20.06 | 1,472 ms | 267 ms |
| 25,000, deferred | 1,804 | 26,809 | 50.19 | 1,447 ms | 1,050 ms |

The first three measurements predate point loading. In those runs a first
create still loaded every item, including the archive. Repeating the
scenario on the compact build after enabling keyed reads gave the
following results. Each run also created and signed in a second user.

| Archive items | D1 file size | Rows copied at readiness | Through sign-in | SQLite MiB | Go MiB | Cold readiness | First create |
| ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| 5,000 | 30 MB | 1,804 | 1,805 | 13.875 | 72.5 | 1,188 ms | 55 ms |
| 25,000 | 125 MB | 1,804 | 1,805 | 13.875 | 72.5 | 1,196 ms | 56 ms |
| 100,000 | 487 MB | 1,804 | 1,805 | 13.875 | 73.5 | 1,205 ms | 56 ms |

These figures measure Wasm linear memory and rows imported into the
preview, excluding the JS heap, D1's own work and browser memory. The
archive was in another workspace. A delete, workspace move or unfamiliar
statement can still trigger a large copy.

In another run with 100,000 archived items, Playwright changed a status,
moved one card twice, then moved three cards together. This brought the
preview to 1,808 rows. Moving 500 archive cards in a single request loaded
501 additional rows and grew SQLite to 16.69 MiB. A D1 query confirmed
the requested order. Moving 501 returned 400 and preserved the order.

For the active board, Playwright opened, edited and reloaded a workspace
with 5,006 cards. The board showed the first page after 1.39 seconds and
all cards after 3.56 seconds. Local timings include browser rendering.

With 10,005 unfinished items and one completed item, the native and
Worker boards both displayed 10,001. Windshift
[caps the count per query at 10,000](../../internal/repository/item_list.go).
The UI followed the reported ten pages of unfinished items. On both
servers an explicit page 11 request returned the same five additional
IDs. An edit to the additional card with ID 10,005 survived reload. The
Worker displayed 10,001 after about 7.2 seconds, the native server after
4.8 seconds. The public viewer has its own 500-item limit.

## Concurrent reads and disconnects

Playwright created eight members in separate browser contexts. Each
requested three pages of 1,000 unfinished cards. For each page the test
compared the ordered IDs across sessions. The three rounds took 3.72
seconds for summaries and 4.20 seconds with full descriptions. All eight
members then edited separate items simultaneously. The test checked
the eight saved titles in D1 and found no foreign key errors.

The local workerd inspector sampled each isolate about every 35 ms when
available. Each estimate adds Wasm linear memory to the inspector's used
JS heap, embedder heap and backing storage. Some allocations may overlap
and a short spike may go unsampled. The D1 service, R2 and browser are
outside these figures. Each column gives its own maximum in MiB.

| Compact build workload | Go linear memory | Application estimate | Database estimate |
| --- | ---: | ---: | ---: |
| Setup, edit, users, 1, 12 and 50 MiB uploads, mobile and public views | 73 | 89.22 | 22.91 |
| Board with 5,006 cards | 84 | 102.41 | 25.30 |
| Board with 10,006 cards | 87 | 104.84 | 26.50 |
| Eight members, summaries and edits | 89.5 | 110.60 | 24.89 |
| Eight members, full records and edits | 84.75 | 116.01 | 37.17 |

These figures do not establish a safe hosted concurrency limit. The
largest sample leaves little room under the [Workers memory limit](https://developers.cloudflare.com/workers/platform/limits/#memory).
Heavy reports, imports, image decoding and provider calls can overlap
with board requests.

**Cancellation before response headers is a local limitation.** The
[request signal](https://developers.cloudflare.com/workers/runtime-apis/request/#properties)
reaches Go when fired. In a test with two reads deliberately taking 1.5
seconds, an injected abort canceled four queued reads. When Chrome aborted
six requests before headers, the local Worker received no abort event and
the next list request waited about 4.2 seconds. A parallel edit still
succeeded. A standalone workerd HTTP listener reproduced this with both
closed and reset sockets, even with request signals explicitly enabled.
Cancellation of open event streams after headers passed the 40-round
disconnect test. Repeat both scenarios on a hosted deployment.
