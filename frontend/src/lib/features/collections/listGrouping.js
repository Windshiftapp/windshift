import { getSystemFieldName, getSystemFieldType } from '../../stores/fieldConfig.js';
import { moneyFieldAmount } from '../../utils/customFieldTypes.js';
import { formatDateOnly } from '../../utils/dateFormatter.js';
import { formatMoney } from '../../utils/money.js';
import { fieldOptionsObject, resolveOptionLabel } from '../../utils/optionUtils.js';
import { durationToString } from '../../utils/timeUtils.js';

const SINGLE_VALUE_SYSTEM_GROUP_FIELDS = [
  'status',
  'priority',
  'assignee',
  'iteration',
  'project',
  'item_type',
];

const SINGLE_VALUE_CUSTOM_GROUP_FIELD_TYPES = new Set([
  'select',
  'user',
  'iteration',
  'milestone',
  'asset',
  'portalcustomer',
  'customerorganisation',
  'boolean',
  'checkbox',
  'date',
]);

const NO_VALUE_GROUP_KEY = 'none';

/**
 * @typedef {{ field_type: 'system'|'custom', field_identifier: string }} ListGroupField
 * @typedef {{ field: ListGroupField, value: string, label: string, testId: string }} ListGroupOption
 */

/**
 * Serialize a group field for view state.
 * @param {ListGroupField|null|undefined} field
 * @returns {string}
 */
export function serializeListGroupField(field) {
  return field ? `${field.field_type}:${field.field_identifier}` : '';
}

/**
 * @param {string|null|undefined} value
 * @returns {ListGroupField|null}
 */
export function parseListGroupField(value) {
  if (!value || typeof value !== 'string') return null;
  const separator = value.indexOf(':');
  if (separator <= 0) return null;
  const field_type = value.slice(0, separator);
  const field_identifier = value.slice(separator + 1);
  if (!field_identifier) return null;
  if (field_type !== 'system' && field_type !== 'custom') return null;
  return { field_type, field_identifier };
}

/**
 * Fields offered by the list's group-by control.
 *
 * @param {Array<{ id: number|string, name: string, field_type: string, options?: any }>} customFieldDefinitions
 * @returns {ListGroupOption[]}
 */
export function listGroupOptions(customFieldDefinitions = []) {
  /** @type {ListGroupOption[]} */
  const options = [];

  for (const identifier of SINGLE_VALUE_SYSTEM_GROUP_FIELDS) {
    /** @type {ListGroupField} */
    const field = { field_type: 'system', field_identifier: identifier };
    options.push({
      field,
      value: serializeListGroupField(field),
      label: getSystemFieldName(identifier),
      testId: `list-group-by-system-${identifier}`,
    });
  }

  for (const definition of customFieldDefinitions) {
    if (!isGroupableCustomField(definition)) continue;
    /** @type {ListGroupField} */
    const field = { field_type: 'custom', field_identifier: String(definition.id) };
    options.push({
      field,
      value: serializeListGroupField(field),
      label: definition.name || String(definition.id),
      testId: `list-group-by-custom-${definition.id}`,
    });
  }

  return options;
}

/**
 * @param {{ field_type?: string, options?: any }} definition
 * @returns {boolean}
 */
function isGroupableCustomField(definition) {
  if (!SINGLE_VALUE_CUSTOM_GROUP_FIELD_TYPES.has(definition.field_type)) return false;
  if (definition.field_type !== 'asset') return true;
  try {
    return fieldOptionsObject(definition.options)?.multi !== true;
  } catch {
    return true;
  }
}

function userName(user) {
  if (!user) return '';
  const full = `${user.first_name ?? ''} ${user.last_name ?? ''}`.trim();
  return full || user.username || user.name || user.email || '';
}

function catalogName(entry) {
  return entry?.display_name || entry?.name || '';
}

function customFieldValue(item, identifier) {
  const values = item?.custom_field_values;
  if (!values) return null;
  return values[identifier] ?? values[String(identifier)] ?? null;
}

function findById(entries = [], id) {
  if (id === null || id === undefined || id === '') return null;
  return entries.find((entry) => String(entry.id) === String(id)) ?? null;
}

function isReferenceValue(value) {
  return value !== null && typeof value === 'object' && !Array.isArray(value);
}

function referenceId(value) {
  if (isReferenceValue(value)) return value.id ?? null;
  return value ?? null;
}

/**
 * @param {any} value
 * @param {Array<{ id: number|string, name?: string }>} entries
 * @param {string} fallback
 * @returns {{ key: string, label: string, noValue: boolean }}
 */
function resolveReferenceGroup(value, entries, fallback = '') {
  const id = referenceId(value);
  const lookedUp = findById(entries, id);
  const label =
    (isReferenceValue(value) ? value.name || userName(value) : '') ||
    catalogName(lookedUp) ||
    fallback ||
    (id === null || id === undefined ? '' : String(id));
  return referenceGroupResult(id, label);
}

function referenceGroupResult(id, label) {
  if (!label && (id === null || id === undefined)) {
    return { key: NO_VALUE_GROUP_KEY, label: '', noValue: true };
  }
  const resolvedLabel = label || String(id);
  return {
    key: id === null || id === undefined ? `name:${resolvedLabel}` : String(id),
    label: resolvedLabel,
    noValue: false,
  };
}

/**
 * @typedef {{
 *   statuses?: any[],
 *   priorities?: any[],
 *   users?: any[],
 *   milestones?: any[],
 *   iterations?: any[],
 *   projects?: any[],
 *   itemTypes?: any[],
 *   assetLabel?: (id: any) => string|undefined,
 *   labels?: { noValue?: string, yes?: string, no?: string },
 * }} ListGroupContext
 */

/**
 * Resolve one item's group. Every item belongs to exactly one group; a missing
 * value becomes the shared no-value group.
 *
 * @param {any} item
 * @param {ListGroupField} field
 * @param {ListGroupContext} context
 * @returns {{ key: string, label: string, color?: string, noValue: boolean }}
 */
export function resolveListGroupValue(item, field, context = {}) {
  if (field.field_type === 'system') {
    return resolveSystemGroupValue(item, field.field_identifier, context);
  }
  return resolveCustomGroupValue(item, field.field_identifier, context);
}

function noValueGroup(context) {
  return {
    key: NO_VALUE_GROUP_KEY,
    label: context.labels?.noValue || 'No value',
    noValue: true,
  };
}

function resolveSystemGroupValue(item, identifier, context) {
  if (identifier === 'status') {
    const status = findById(context.statuses, item.status_id);
    if (item.status_id === null || item.status_id === undefined) return noValueGroup(context);
    return {
      key: String(item.status_id),
      label: catalogName(status) || item.status_name || String(item.status_id),
      color: status?.color,
      noValue: false,
    };
  }

  if (identifier === 'priority') {
    if (item.priority_id === null || item.priority_id === undefined) return noValueGroup(context);
    const priority = findById(context.priorities, item.priority_id);
    return {
      key: String(item.priority_id),
      label: catalogName(priority) || item.priority_name || String(item.priority_id),
      color: priority?.color,
      noValue: false,
    };
  }

  if (identifier === 'assignee') {
    if (item.assignee_id === null || item.assignee_id === undefined) return noValueGroup(context);
    const user = findById(context.users, item.assignee_id);
    return {
      key: String(item.assignee_id),
      label: userName(user) || item.assignee_name || String(item.assignee_id),
      noValue: false,
    };
  }

  if (identifier === 'iteration') {
    if (item.iteration_id === null || item.iteration_id === undefined) return noValueGroup(context);
    const iteration = findById(context.iterations, item.iteration_id);
    return {
      key: String(item.iteration_id),
      label: catalogName(iteration) || item.iteration_name || String(item.iteration_id),
      noValue: false,
    };
  }

  if (identifier === 'project') {
    if (item.project_id === null || item.project_id === undefined) return noValueGroup(context);
    const project = findById(context.projects, item.project_id);
    return {
      key: String(item.project_id),
      label: catalogName(project) || item.project_name || String(item.project_id),
      color: project?.color,
      noValue: false,
    };
  }

  if (identifier === 'item_type') {
    if (item.item_type_id === null || item.item_type_id === undefined) return noValueGroup(context);
    const itemType = findById(context.itemTypes, item.item_type_id);
    return {
      key: String(item.item_type_id),
      label: catalogName(itemType) || item.item_type_name || String(item.item_type_id),
      color: itemType?.color,
      noValue: false,
    };
  }

  return noValueGroup(context);
}

function resolveCustomGroupValue(item, identifier, context) {
  const definition = (context.customFieldDefinitions || []).find(
    (field) => String(field.id) === String(identifier)
  );
  const value = customFieldValue(item, identifier);
  if (!definition) return noValueGroup(context);

  if (definition.field_type === 'select') {
    if (value === null || value === undefined || value === '') return noValueGroup(context);
    const optionValue = isReferenceValue(value) ? value.id : value;
    return {
      key: String(optionValue),
      label: resolveOptionLabel(definition.options, optionValue) || String(optionValue),
      noValue: false,
    };
  }

  if (definition.field_type === 'user') {
    if (!hasReference(value)) return noValueGroup(context);
    const id = referenceId(value);
    const user = findById(context.users, id);
    return referenceGroupResult(
      id,
      (isReferenceValue(value) ? userName(value) || value.name : '') || userName(user)
    );
  }

  if (definition.field_type === 'iteration') {
    if (!hasReference(value)) return noValueGroup(context);
    return resolveReferenceGroup(value, context.iterations);
  }

  if (definition.field_type === 'milestone') {
    if (!hasReference(value)) return noValueGroup(context);
    return resolveReferenceGroup(value, context.milestones);
  }

  if (definition.field_type === 'asset') {
    if (!hasReference(value)) return noValueGroup(context);
    const asset = Array.isArray(value) ? value[0] : value;
    const id = referenceId(asset);
    const embeddedLabel = isReferenceValue(asset)
      ? asset.title || asset.name || asset.asset_tag
      : '';
    return referenceGroupResult(id, embeddedLabel || context.assetLabel?.(id));
  }

  if (definition.field_type === 'portalcustomer') {
    if (!hasReference(value)) return noValueGroup(context);
    const id = referenceId(value);
    return referenceGroupResult(id, isReferenceValue(value) ? value.name || value.email : '');
  }

  if (definition.field_type === 'customerorganisation') {
    if (!hasReference(value)) return noValueGroup(context);
    const id = referenceId(value);
    return referenceGroupResult(id, isReferenceValue(value) ? value.name : '');
  }

  if (definition.field_type === 'boolean' || definition.field_type === 'checkbox') {
    if (value === null || value === undefined || value === '') return noValueGroup(context);
    const checked = readBoolean(value);
    return {
      key: checked ? 'true' : 'false',
      label: checked ? context.labels?.yes || 'Yes' : context.labels?.no || 'No',
      noValue: false,
    };
  }

  if (definition.field_type === 'date') {
    if (typeof value !== 'string' || value === '') return noValueGroup(context);
    return {
      key: value.slice(0, 10),
      label: formatDateOnly(value) || value,
      noValue: false,
    };
  }

  return noValueGroup(context);
}

function hasReference(value) {
  if (value === null || value === undefined || value === '') return false;
  if (Array.isArray(value)) return value.length > 0;
  return true;
}

function readBoolean(value) {
  if (typeof value === 'boolean') return value;
  if (typeof value === 'number') return value !== 0;
  if (typeof value === 'string') {
    return !['false', '0', 'no', 'off', ''].includes(value.trim().toLowerCase());
  }
  return Boolean(value);
}

/**
 * Group items in their current display order. The no-value group moves to the
 * end so partially filled lists stay readable.
 *
 * @param {any[]} items
 * @param {ListGroupField} field
 * @param {ListGroupContext} context
 * @returns {Array<{ key: string, label: string, color?: string, noValue: boolean, items: any[] }>}
 */
export function buildListGroups(items = [], field, context = {}) {
  const groups = new Map();
  for (const item of items) {
    const value = resolveListGroupValue(item, field, context);
    let group = groups.get(value.key);
    if (!group) {
      group = {
        key: value.key,
        label: value.label,
        color: value.color,
        noValue: value.noValue,
        items: [],
      };
      groups.set(value.key, group);
    }
    group.items.push(item);
  }

  const ordered = [...groups.values()];
  const withValue = ordered.filter((group) => !group.noValue);
  const withoutValue = ordered.filter((group) => group.noValue);
  return [...withValue, ...withoutValue];
}

/**
 * Visible numeric columns that can show a sum.
 *
 * @param {Array<{ field_type: string, field_identifier: string }>} columns
 * @param {Array<{ id: number|string, field_type: string, options?: any }>} customFieldDefinitions
 * @returns {Array<{ column: any, index: number, kind: 'number'|'duration'|'money', currency?: string, fieldIdentifier: string }>}
 */
export function listAggregateColumns(columns = [], customFieldDefinitions = []) {
  /** @type {Array<{ column: any, index: number, kind: 'number'|'duration'|'money', currency?: string, fieldIdentifier: string }>} */
  const aggregates = [];

  columns.forEach((column, index) => {
    if (column.field_type === 'system') {
      const type = getSystemFieldType(column.field_identifier);
      if (type === 'number') {
        aggregates.push({
          column,
          index,
          kind: 'number',
          fieldIdentifier: column.field_identifier,
        });
      } else if (type === 'duration') {
        aggregates.push({
          column,
          index,
          kind: 'duration',
          fieldIdentifier: column.field_identifier,
        });
      }
      return;
    }

    if (column.field_type !== 'custom') return;
    const definition = customFieldDefinitions.find(
      (field) => String(field.id) === String(column.field_identifier)
    );
    if (!definition) return;
    if (definition.field_type === 'number') {
      aggregates.push({ column, index, kind: 'number', fieldIdentifier: column.field_identifier });
    } else if (definition.field_type === 'money') {
      aggregates.push({
        column,
        index,
        kind: 'money',
        currency: pinnedCurrency(definition),
        fieldIdentifier: column.field_identifier,
      });
    }
  });

  return aggregates;
}

function pinnedCurrency(definition) {
  try {
    const currency = fieldOptionsObject(definition.options)?.currency;
    return typeof currency === 'string' && /^[A-Za-z]{3}$/.test(currency.trim())
      ? currency.trim().toUpperCase()
      : '';
  } catch {
    return '';
  }
}

function readNumericValue(item, fieldIdentifier) {
  if (fieldIdentifier === 'story_points') return item.story_points;
  if (fieldIdentifier === 'estimate') return item.estimate_minutes;
  return customFieldValue(item, fieldIdentifier);
}

const MAX_AGGREGATE_DECIMALS = 12;

function decimalPlaces(value) {
  const text = String(value);
  if (text.includes('e')) return MAX_AGGREGATE_DECIMALS;
  const dot = text.indexOf('.');
  return dot === -1 ? 0 : Math.min(text.length - dot - 1, MAX_AGGREGATE_DECIMALS);
}

function sumDecimalAmounts(amounts) {
  let places = 0;
  for (const amount of amounts) places = Math.max(places, decimalPlaces(amount));
  const factor = 10 ** places;
  let scaled = 0;
  for (const amount of amounts) scaled += Math.round(amount * factor);
  return { sum: scaled / factor, count: amounts.length };
}

/**
 * Sum every aggregate column over the given rows.
 *
 * @param {any[]} items
 * @param {ReturnType<typeof listAggregateColumns>} aggregateColumns
 * @param {{ defaultCurrency?: string }} [options]
 * @returns {Map<string, { kind: 'number'|'duration'|'money', sum: number, count: number, byCurrency: Map<string, number> }>}
 */
export function aggregateListItems(items = [], aggregateColumns = [], options = {}) {
  const defaultCurrency = options.defaultCurrency || 'USD';
  const result = new Map();

  for (const { fieldIdentifier, kind, currency } of aggregateColumns) {
    const byCurrencyAmounts = new Map();
    const numbers = [];

    for (const item of items) {
      const raw = readNumericValue(item, fieldIdentifier);
      if (kind === 'money') {
        const amount = moneyFieldAmount(raw);
        if (amount === '') continue;
        const code = resolveMoneyCurrency(raw, currency, defaultCurrency);
        const amounts = byCurrencyAmounts.get(code) ?? [];
        amounts.push(amount);
        byCurrencyAmounts.set(code, amounts);
        continue;
      }

      const amount = Number(raw);
      if (raw === null || raw === undefined || raw === '' || !Number.isFinite(amount)) continue;
      numbers.push(amount);
    }

    if (kind === 'money') {
      const byCurrency = new Map();
      let count = 0;
      for (const [code, amounts] of byCurrencyAmounts) {
        byCurrency.set(code, sumDecimalAmounts(amounts).sum);
        count += amounts.length;
      }
      const combined = sumDecimalAmounts([...byCurrency.values()]);
      result.set(fieldIdentifier, {
        kind,
        sum: combined.sum,
        count,
        byCurrency,
      });
      continue;
    }

    result.set(fieldIdentifier, { kind, ...sumDecimalAmounts(numbers), byCurrency: new Map() });
  }

  return result;
}

function resolveMoneyCurrency(raw, pinnedCurrency, defaultCurrency) {
  if (isReferenceValue(raw) && typeof raw.currency === 'string' && raw.currency.trim()) {
    return raw.currency.trim().toUpperCase();
  }
  return pinnedCurrency || defaultCurrency;
}

/**
 * Render one aggregate for a group header or the total row.
 *
 * @param {{ kind: 'number'|'duration'|'money', sum: number, count: number, byCurrency: Map<string, number> }|undefined} aggregate
 * @param {{ locale?: string, numberFormatter?: Intl.NumberFormat }} [options]
 * @returns {string}
 */
export function formatListAggregate(aggregate, options = {}) {
  if (!aggregate || aggregate.count === 0) return '-';
  if (aggregate.kind === 'duration') {
    return durationToString(aggregate.sum, { withDays: true });
  }
  if (aggregate.kind === 'money') {
    return [...aggregate.byCurrency.entries()]
      .map(([currency, amount]) => formatMoney(amount, currency, options.locale))
      .join(' + ');
  }
  const formatter =
    options.numberFormatter ?? new Intl.NumberFormat(options.locale, { maximumFractionDigits: 20 });
  return formatter.format(aggregate.sum);
}
