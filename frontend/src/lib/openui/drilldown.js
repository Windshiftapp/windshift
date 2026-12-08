import { DEFAULT_UNKNOWN_LABEL } from './aggregate.js';
import { fieldValue } from './querySpec.js';

export const SEARCH_PATH = '/search';

const DERIVED_FIELDS = new Map([
  ['status', { field: 'status' }],
  ['priority', { field: 'priority' }],
  ['type', { field: 'type' }],
  ['assignee', { field: 'assignee', idField: 'assigneeId', idRow: 'assignee_id' }],
  ['workspace', { field: 'workspace', idField: 'workspaceId', idRow: 'workspace_id' }],
]);

/**
 * Build the Search URL for a CQL expression.
 * @param {string} [query]
 * @returns {string}
 */
export function searchHref(query) {
  const cql = String(query ?? '').trim();
  if (!cql) return SEARCH_PATH;
  return `${SEARCH_PATH}?raw=${encodeURIComponent(cql)}`;
}

/**
 * Join CQL expressions with AND, parenthesizing each one so an `OR` inside a
 * part keeps its meaning.
 * @param {...(string|null|undefined)} parts
 * @returns {string}
 */
export function combineCql(...parts) {
  const filters = parts.map((part) => String(part ?? '').trim()).filter(Boolean);
  if (filters.length <= 1) return filters[0] ?? '';
  return filters.map((filter) => `(${filter})`).join(' AND ');
}

function quoteCql(value) {
  return `"${String(value).replaceAll('\\', '\\\\').replaceAll('"', '\\"')}"`;
}

function findGroupLink(groupLinks, label) {
  if (!Array.isArray(groupLinks)) return null;
  return groupLinks.find((link) => link && link.label === label) ?? null;
}

function rowLabel(row, groupBy) {
  const value = fieldValue(row, groupBy);
  return value === undefined || value === null || value === ''
    ? DEFAULT_UNKNOWN_LABEL
    : String(value);
}

function hasCaseVariant(rows, groupBy, label) {
  const lower = label.toLowerCase();
  for (const row of rows ?? []) {
    const other = rowLabel(row, groupBy);
    if (other !== label && other.toLowerCase() === lower) return true;
  }
  return false;
}

/**
 * Ids behind one display label, so a workspace or person is matched exactly.
 * @param {Array<object>|undefined} rows
 * @param {string} groupBy
 * @param {string} label
 * @param {string} idRow
 * @returns {number[]}
 */
function identityIds(rows, groupBy, label, idRow) {
  const ids = new Set();
  for (const row of rows ?? []) {
    if (rowLabel(row, groupBy) !== label) continue;
    const id = Number(fieldValue(row, idRow));
    if (Number.isInteger(id) && id > 0) ids.add(id);
  }
  return [...ids].sort((a, b) => a - b);
}

/**
 * Resolve the CQL for one group.
 *
 * @param {object} options
 * @param {string} [options.query] the chart's own CQL
 * @param {string} options.groupBy the component's `group_by`
 * @param {string} options.label the group label as displayed
 * @param {Array<{label: string, query?: string}>} [options.groupLinks] program-supplied filters
 * @param {Array<object>} [options.rows] the chart's rows, used to resolve ids
 * @returns {string|null} CQL to search for, or null when the group is not drillable
 */
export function groupFilterCql({ query, groupBy, label, groupLinks, rows }) {
  const explicit = findGroupLink(groupLinks, label);
  if (explicit) return combineCql(query, explicit.query);

  const derived = DERIVED_FIELDS.get(String(groupBy ?? '').toLowerCase());
  if (!derived) return null;

  const nameFilter = `${derived.field} = ${quoteCql(label)}`;
  const ids = derived.idField ? identityIds(rows, groupBy, label, derived.idRow) : [];
  const idFilter = ids.length ? `${derived.idField} IN (${ids.join(', ')})` : null;
  const valueFilter = idFilter ?? nameFilter;

  if (label === DEFAULT_UNKNOWN_LABEL) {
    const extra = idFilter ?? (derived.idField ? null : nameFilter);
    const filter = extra ? `(${derived.field} IS NULL OR ${extra})` : `${derived.field} IS NULL`;
    return combineCql(query, filter);
  }

  if (!derived.idField && hasCaseVariant(rows, groupBy, label)) return null;

  return combineCql(query, valueFilter);
}

/**
 * Resolve one Search URL per group, aligned with `buckets`.
 *
 * Assets have no Search surface, so an asset chart never links. A missing
 * `searchHref` callback (the widget builder preview) disables links too, so
 * editing a widget cannot navigate the app away from the builder.
 *
 * @param {Array<{label: string}>} buckets
 * @param {object} options
 * @param {string} [options.query]
 * @param {string} [options.groupBy]
 * @param {Array<{label: string, query?: string}>} [options.groupLinks]
 * @param {Array<object>} [options.rows]
 * @param {'item'|'asset'} [options.entity]
 * @param {((cql: string) => string|null) | null | undefined} [options.searchHref]
 * @returns {Array<string|null>}
 */
export function groupSearchLinks(buckets, options = {}) {
  const groups = buckets ?? [];
  const { query, groupBy, groupLinks, rows, entity, searchHref: toHref } = options;
  if (entity === 'asset' || typeof toHref !== 'function') {
    return groups.map(() => null);
  }
  return groups.map((bucket) => {
    const cql = groupFilterCql({
      query,
      groupBy,
      label: bucket.label,
      groupLinks,
      rows,
    });
    return cql === null ? null : toHref(cql);
  });
}
