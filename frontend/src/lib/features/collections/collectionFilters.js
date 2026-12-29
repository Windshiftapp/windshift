/**
 * Applies the optional completed-item visibility filter used by collection
 * views. Backlogs pass hideCompleted=false because their configured status IDs
 * are already the authoritative visibility rule.
 */
export function collectionSubFilterQL(subFilterQL = '', { hideCompleted = true } = {}) {
  if (!hideCompleted) return subFilterQL;
  return subFilterQL ? `(${subFilterQL}) AND status_completed = false` : 'status_completed = false';
}

export const MIN_COLLECTION_SEARCH_LENGTH = 3;

export function normalizeCollectionSearchTerm(value = '') {
  const term = String(value ?? '').trim();
  return [...term].length >= MIN_COLLECTION_SEARCH_LENGTH ? term : '';
}

function escapeQlString(value) {
  return value.replace(/\\/g, '\\\\').replace(/"/g, '\\"');
}

export function collectionTreeSearchQL(search = '') {
  const term = normalizeCollectionSearchTerm(search);
  if (!term) return '';
  const quoted = `"${escapeQlString(term)}"`;
  return `title ~ ${quoted} OR key = ${quoted}`;
}
