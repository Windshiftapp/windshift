import { DEFAULT_UNKNOWN_LABEL } from './aggregate.js';

export const SEARCH_PATH = '/search';

const DERIVED_FIELDS = new Map([
  ['status', 'status'],
  ['priority', 'priority'],
  ['type', 'type'],
  ['assignee', 'assignee'],
  ['workspace', 'workspace'],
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

/**
 * Resolve the CQL for one group.
 *
 * @param {object} options
 * @param {string} [options.query] the chart's own CQL
 * @param {string} options.groupBy the component's `group_by`
 * @param {string} options.label the group label as displayed
 * @param {Array<{label: string, query?: string}>} [options.groupLinks] program-supplied filters
 * @returns {string|null} CQL to search for, or null when the group is not drillable
 */
export function groupFilterCql({ query, groupBy, label, groupLinks }) {
  const explicit = findGroupLink(groupLinks, label);
  if (explicit) return combineCql(query, explicit.query);

  const field = DERIVED_FIELDS.get(String(groupBy ?? '').toLowerCase());
  if (!field) return null;

  const filter =
    label === DEFAULT_UNKNOWN_LABEL ? `${field} IS NULL` : `${field} = ${quoteCql(label)}`;
  return combineCql(query, filter);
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
 * @param {'item'|'asset'} [options.entity]
 * @param {((cql: string) => string|null) | null | undefined} [options.searchHref]
 * @returns {Array<string|null>}
 */
export function groupSearchLinks(buckets, options = {}) {
  const groups = buckets ?? [];
  const { query, groupBy, groupLinks, entity, searchHref: toHref } = options;
  if (entity === 'asset' || typeof toHref !== 'function') {
    return groups.map(() => null);
  }
  return groups.map((bucket) => {
    const cql = groupFilterCql({ query, groupBy, label: bucket.label, groupLinks });
    return cql === null ? null : toHref(cql);
  });
}
