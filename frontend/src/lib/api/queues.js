import { fetchV2Data } from './core.js';

// Persisted named filters (WI-1603 / WI-1730). A queue row scoped to a
// collection — or, without a collection, to the workspace default view — is a
// reusable saved filter that collection views surface as a switchable view.
// Built-in support-queue presets share the table but are filtered out by the
// caller.

function scopeRoot(workspaceKey, collectionId) {
  if (collectionId) return `/collections/${collectionId}`;
  if (workspaceKey) return `/workspaces/${encodeURIComponent(workspaceKey)}`;
  return null;
}

function scopePath(workspaceKey, collectionId) {
  const root = scopeRoot(workspaceKey, collectionId);
  return root ? `${root}/queues` : null;
}

const MERGE_PATCH = { 'Content-Type': 'application/merge-patch+json' };

export const queues = {
  list: (workspaceKey, collectionId) => fetchV2Data(scopePath(workspaceKey, collectionId)),
  create: (workspaceKey, collectionId, data) =>
    fetchV2Data(scopePath(workspaceKey, collectionId), {
      method: 'POST',
      body: JSON.stringify(data),
    }),
  update: (id, data) =>
    fetchV2Data(`/queues/${id}`, {
      method: 'PATCH',
      headers: MERGE_PATCH,
      body: JSON.stringify(data),
    }),
  remove: (id) => fetchV2Data(`/queues/${id}`, { method: 'DELETE' }),
  reorder: (workspaceKey, collectionId, ids) =>
    fetchV2Data(`${scopePath(workspaceKey, collectionId)}/order`, {
      method: 'PUT',
      body: JSON.stringify({ ids }),
    }),
  // The support queue panel: groups with their distinct ticket totals, the
  // visible queues in panel order, and whether the caller manages them.
  layout: (workspaceKey, collectionId, options = {}) =>
    fetchV2Data(`${scopePath(workspaceKey, collectionId)}/layout`, options),
  saveLayout: (workspaceKey, collectionId, layout) =>
    fetchV2Data(`${scopePath(workspaceKey, collectionId)}/layout`, {
      method: 'PUT',
      body: JSON.stringify(layout),
    }),
  // Built-in presets keep their name and filter; only visibility, group and
  // the hidden flag change.
  updateBuiltin: (workspaceKey, collectionId, key, data) =>
    fetchV2Data(`${scopePath(workspaceKey, collectionId)}/builtins/${encodeURIComponent(key)}`, {
      method: 'PUT',
      body: JSON.stringify(data),
    }),
};

export const queueGroups = {
  create: (workspaceKey, collectionId, data) =>
    fetchV2Data(`${scopeRoot(workspaceKey, collectionId)}/queue-groups`, {
      method: 'POST',
      body: JSON.stringify(data),
    }),
  update: (id, data) =>
    fetchV2Data(`/queue-groups/${id}`, {
      method: 'PATCH',
      headers: MERGE_PATCH,
      body: JSON.stringify(data),
    }),
  remove: (id) => fetchV2Data(`/queue-groups/${id}`, { method: 'DELETE' }),
};
