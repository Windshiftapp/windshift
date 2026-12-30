# Windshift web fragments

Use `extensions` in `manifest.json` to add actions, panels, tabs, widgets or
navigation to an installed plugin. The same declarations can come from WASM
`get_metadata`. Windshift combines both lists before registration. The
[location catalog](../internal/plugins/locations.go) defines the supported
points and kinds. The tables below cover all 58 locations.

## Example: reveal build results on an item

Add these fields to the manifest of a plugin named `delivery`. Package
`builds.html` and its scripts under `assets/`.

```json
{
  "name": "delivery",
  "version": "1.0.0",
  "entryPoint": "plugin.wasm",
  "extensions": [
    {
      "point": "item.detail.actions", "kind": "section",
      "id": "tools", "label": "Delivery", "order": 10
    },
    {
      "point": "item.detail.actions", "kind": "item",
      "id": "show", "label": "Show builds", "section": "delivery:tools",
      "target": { "reveal": "delivery:results" }
    },
    {
      "point": "item.detail.sidebar", "kind": "panel",
      "id": "results", "label": "Build results", "component": "builds.html",
      "when": { "workspaceIds": [12, 18], "itemTypeIds": [4] }
    }
  ]
}
```

On a matching item, **Delivery → Show builds** expands and focuses the sidebar
panel. The panel also opens directly. If the panel is hidden, its action and
empty section disappear. Opening the menu alone loads no plugin code.

## Registration and placement

- Use a stable `id` unique across the plugin. Start with an ASCII letter or
  digit and use letters, digits, `.`, `_` or `-`. Windshift assigns the key
  `pluginName:id`. Use that key for references. Changing it breaks saved
  widgets and links. Keep `label` short; `description` and `icon` are optional.
- `kind` defaults to the point's primary kind. An **item** opens a dialog,
  navigates or selects a tab according to its host. A **panel** is embedded;
  a **widget** is a panel added through layout customization. A **menu** in
  the tables accepts items and optional `kind: "section"` headings.
  `editor.markdown` has its own **provider** protocol.
- Supply `component` as an asset-relative document path. Use a canonical
  path without wildcards or traversal. The admin points default to `index.html`.
  Sections and reveal actions have no component. Only `item.detail.actions`
  supports `target.reveal`, pointing to the same plugin's sidebar panel.
- Omit `section` for the host's default plugin area. A menu item may name a
  section at the same point from the same plugin. Sections cannot nest.
  Sections and their children are ordered independently by ascending `order`
  (default `0`), then qualified key. Native items retain their positions.
- Use `when.workspaceIds`, `when.itemTypeIds` (arrays of positive integers)
  and `when.canEdit: true` to narrow visibility. Conditions combine with AND.
  Missing facts hide the entry. For bulk actions every selected item must
  match. `when` is not supported on `admin.*` points or `editor.markdown`; those
  use their own access and scope rules.
- Invalid declarations or references reject registration. Unknown legacy
  points without `kind` are logged and ignored. Discovery includes enabled
  plugins subject to the installation's license policy.

## Rendering and access

Staff discovery uses `GET /api/plugins/extensions` (optional `?point=…`).
The host filters the result by audience and checks the active resource and
permissions. These checks control placement. Authorize every API operation
on the server, including direct requests. Set `assets` policies independently;
the default is `session`. Protect administrator-only documents and scripts
with `admin`. Keep secrets out of descriptors and layout configuration.
Staff iframes run trusted plugin code on the application origin.

Register the message handler before sending `plugin:ready`. Example script
for `builds.html` with a `<div id="results"></div>`:

```js
window.addEventListener('message', ({ source, origin, data }) => {
  if (source !== parent || origin !== location.origin) return;
  if (data?.type !== 'host:fragmentInit' || data.key !== 'delivery:results') return;
  const { itemId, workspaceId } = data.context;
  document.getElementById('results').textContent = `Workspace ${workspaceId}, item ${itemId}`;
  parent.postMessage({ type: 'plugin:resize', height: document.body.scrollHeight }, origin);
});
parent.postMessage({ type: 'plugin:ready' }, location.origin);
```

The host sends `{type: "host:fragmentInit", point, key, context}` to the
ready frame. Treat IDs as opaque strings or numbers. Context holds the
identifiers below, plus `canEdit` where the host knows it. Optional fields
can be absent or null. Expect a fresh frame when the context changes.
Collapsed panels and inactive tabs do not mount frames. A frame that fails
to signal readiness within 15 seconds shows a local error. See the
[bridge](../frontend/src/lib/services/PluginBridge.js) for theme and dialog messages.

## Location reference

### Global tools and account

| Point | Kind and placement | Context |
| --- | --- | --- |
| `global.navigation` | Item · main sidebar and command palette | Signed-in session |
| `global.user.menu` | Menu · avatar dropdown | Signed-in session |
| `global.commands` | Item · command palette action | Signed-in session |
| `dashboard.widget` | Panel · dashboard customization → Work | `widgetId`, `config` |
| `profile.tab` | Item · current user's profile | `userId` |
| `search.results.actions` | Menu · results toolbar | `searchQuery`, `qlQuery` |

### Workspaces and collections

| Point | Kind and placement | Context |
| --- | --- | --- |
| `workspace.navigation` | Item · workspace tools | `workspaceId` |
| `workspace.overview.widget` | Panel · overview customization → Additional | `workspaceId`, `collectionId`, `widgetId`, `config` |
| `workspace.settings.tab` | Item · workspace administration before Danger Zone | `workspaceId` |
| `workspace.analytics.panel` | Panel · analytics report | `workspaceId`, `startDate`, `endDate` |
| `workspace.queue.actions` | Menu · active queue management | `workspaceId`, `queue` |
| `collection.view` | Item · collection navigation | `collectionId`, enclosing `workspaceId` if present |
| `collection.actions` | Menu · saved collection controls | `collectionId`, `workspaceId` |
| `board.actions` | Menu · board toolbar | `workspaceId` and/or `collectionId` |
| `board.card.actions` | Item · card menu | Item context, `collectionId`, `boardWorkspaceId` |
| `backlog.row.actions` | Item · editable backlog row menu | Item context, `sectionId` |

Workspace links use `/workspaces/{id}/extensions/{key}`. Settings and testing
insert `settings/` or `tests/` before `extensions/`. Collection links use
`/collections/{id}/extensions/{key}` with the workspace prefix when nested.
Global links use `/extensions/{key}`. Delegated management links use
`/manage/{key}`. Each saved widget instance references
`type: "plugin-widget"` and `config.key`; the host resolves the component
from the current registry at its original point.

### Work items and personal tasks

Item context means `itemId`, the item's owning `workspaceId`, `itemTypeId`
and editability. A collection can contain items from different workspaces.

| Point | Kind and placement | Context |
| --- | --- | --- |
| `item.create.panel` | Panel · create dialog after type selection | `workspaceId`, `itemTypeId`; no saved ID |
| `item.detail.actions` | Menu · detail actions dropdown | Item context |
| `item.detail.sidebar` | Panel · detail sidebar | Item context |
| `item.detail.toolbar` | Item · title toolbar | Item context |
| `item.detail.content` | Panel · main column above activity | Item context |
| `item.detail.tab` | Item · activity tabs | Item context |
| `item.comment.actions` | Item · visible comment | `itemId`, `workspaceId`, `commentId` |
| `item.attachment.actions` | Item · attachment row | Item context, `attachmentId` |
| `item.row.actions` | Item · shared table row menu | Item context |
| `item.bulk.actions` | Menu · selection toolbar | `items` with item, workspace and type IDs; `canEdit` for the selection |
| `personal.task.actions` | Item · personal task controls | Task's item context |
| `personal.task.content` | Panel · task body before comments | Task's item context |

### Documents, planning and time

| Point | Kind and placement | Context |
| --- | --- | --- |
| `page.detail.actions` | Menu · saved page toolbar | `workspaceId`, `pageId` |
| `page.detail.content` | Panel · below page body | `workspaceId`, `pageId` |
| `requirement.detail.actions` | Item · requirement toolbar | `workspaceId`, `pageId`, `requirementNumber` |
| `requirement.detail.content` | Panel · requirement footer | `workspaceId`, `pageId`, `requirementNumber` |
| `iteration.detail.actions` | Menu · iteration operations | `iterationId`, optional `workspaceId` |
| `iteration.detail.content` | Panel · progress report | `iterationId`, optional `workspaceId` |
| `milestone.detail.actions` | Menu · milestone operations | `milestoneId`, optional `workspaceId` |
| `milestone.detail.tab` | Item · milestone tabs | `milestoneId`, optional `workspaceId` |
| `time.tab` | Item · time navigation | Signed-in session |
| `time.report.actions` | Item · applied report toolbar | `mode`, `startDate`, `endDate`, optional `reportId` |
| `editor.markdown` | Provider · opted-in Markdown editors | `mode`: `toggle` or `replace`; `entityTypes`: `item`, `page`, `comment`. See [raw editor](markdown-raw-editor/README.md). |

### Teams, customers, assets, testing and agents

| Point | Kind and placement | Context |
| --- | --- | --- |
| `team.detail.tab` | Item · team tabs | `teamId` |
| `organization.detail.content` | Panel · customer organization | `organizationId` |
| `contact.detail.content` | Panel · contact detail | `contactId`, `organizationId` |
| `asset.detail.actions` | Menu · asset operations | `assetId`, `assetSetId` |
| `asset.detail.content` | Panel · direct and embedded asset detail | `assetId`, `assetSetId` |
| `testing.navigation` | Item · enabled workspace Tests navigation | `workspaceId` |
| `testing.case.content` | Panel · test case | `workspaceId`, `testCaseId` |
| `testing.run.content` | Panel · test run | `workspaceId`, `runId` |
| `testing.reports.tab` | Item · test reports | `workspaceId` |
| `agent.profile.tab` | Item · workspace agent profile | `workspaceId`, `agentId` |

### Administration and delegated management

| Point | Kind and placement | Context |
| --- | --- | --- |
| `admin.tab` | Item · system administration and palette | System administrator |
| `admin.sso.tab` | Item · SSO after native OIDC | System administrator |
| `manage.navigation` | Item · delegated management and palette | Non-system-admin with declared `capability`: `canManageChannels` or `canManageAssets` |
| `channel.settings.tab` | Item · managed form or portal channel | `channelId` |
| `asset.set.settings.tab` | Item · managed set settings | `assetSetId` |

Admin routes retain `/admin/{id}` and `/admin/sso?subtab={id}`. Choose a
distinct ID: native destinations win and ambiguous plugin IDs are hidden.
For `admin.tab`, set `section` to `general`, `content-structure`,
`workflow-process`, `integration-links`, `users-access`, `communication`,
`asset-management`, `system` or `plugins` (default). Legacy `group` labels
still work. See the [admin registry](../frontend/src/lib/admin/adminNavigation.js).

```json
{ "point": "admin.tab", "id": "delivery-settings", "label": "Delivery",
  "section": "integration-links", "component": "admin/settings.html" }
```

### Customer portal

| Point | Kind and placement | Context |
| --- | --- | --- |
| `portal.navigation` | Item · portal header action | `slug` |
| `portal.home.content` | Panel · home sections | `slug` |
| `portal.request.actions` | Item · visible request header | `slug`, `requestId` |
| `portal.request.sidebar` | Panel · request details | `slug`, `requestId` |

Only an authenticated portal customer receives these entries through
`/portal/{slug}/user-bootstrap`. Portal frames use `sandbox="allow-scripts"`
and an opaque origin. The host accepts only ready and resize messages from
that frame. The component and its dependencies must be public assets, e.g.
`"assets": [{"path":"public/*","auth":"none"}]` with the operator's public
plugin routes option enabled. Never embed customer data in public files.
