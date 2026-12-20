import { getSystemFieldName, getSystemFieldType } from '../../stores/fieldConfig.js';
import { formatDateOnly } from '../../utils/dateFormatter.js';
import { formatMoney } from '../../utils/money.js';
import { fieldOptionsObject, resolveOptionLabel } from '../../utils/optionUtils.js';
import { objectDisplayName } from '../../utils/systemLabels.js';
import { durationToString } from '../../utils/timeUtils.js';

const systemFields = ['status', 'priority', 'assignee', 'iteration', 'project', 'item_type'];
const customTypes = new Set([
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

function isGroupable(definition) {
  if (!customTypes.has(definition.field_type)) return false;
  if (definition.field_type !== 'asset') return true;
  try {
    return fieldOptionsObject(definition.options)?.multi !== true;
  } catch {
    return false;
  }
}

export function serializeListGroupField(field) {
  return field ? `${field.field_type}:${field.field_identifier}` : '';
}

export function listGroupOptions(customFieldDefinitions = []) {
  const options = systemFields.map((identifier) => ({
    field: { field_type: 'system', field_identifier: identifier },
    value: `system:${identifier}`,
    label: getSystemFieldName(identifier),
    testId: `list-group-by-system-${identifier}`,
  }));
  for (const definition of customFieldDefinitions) {
    if (!isGroupable(definition)) continue;
    options.push({
      field: { field_type: 'custom', field_identifier: String(definition.id) },
      value: `custom:${definition.id}`,
      label: definition.name,
      testId: `list-group-by-custom-${definition.id}`,
    });
  }
  return options;
}

export function indexGroupReferences(entries) {
  return new Map(entries.map((entry) => [String(entry.id), entry]));
}

function userName(user) {
  if (!user) return '';
  const full = `${user.first_name ?? ''} ${user.last_name ?? ''}`.trim();
  return full || user.username || user.name || user.email || '';
}

export function listGroupDisplay(group, field, context) {
  const { key } = group;
  if (key === 'none') return { label: context.labels.noValue, noValue: true };
  if (group.label) return { label: group.label };
  const item = group.items[0];
  const id = field.field_identifier;
  if (field.field_type === 'system') {
    const entry = context.catalogs[id]?.get(id === 'assignee' ? Number(key) : key);
    const name = item?.[`${id}_name`];
    if (id === 'assignee') return { label: userName(entry) || name?.trim() || key };
    return {
      label: objectDisplayName(entry ?? { id: key, name }, id) || key,
      color: entry?.color,
    };
  }
  const definition = context.definitions.get(id);
  const raw = item?.custom_field_values?.[id];
  const value = Array.isArray(raw) ? raw[0] : raw;
  switch (definition?.field_type) {
    case 'select':
    case 'cascading_select':
      return { label: resolveOptionLabel(definition.options, key) || key };
    case 'user':
      return {
        label: userName(context.catalogs.assignee.get(Number(key))) || userName(value) || key,
      };
    case 'asset':
      return {
        label: value?.title || context.assetLabel(key) || value?.name || value?.asset_tag || key,
      };
    case 'boolean':
    case 'checkbox':
      return { label: key === 'true' ? context.labels.yes : context.labels.no };
    case 'date':
      return { label: formatDateOnly(key) || key };
    default:
      return { label: value?.name || value?.email || key };
  }
}

export function listAggregateColumns(columns = [], customFieldDefinitions = []) {
  const definitions = indexGroupReferences(customFieldDefinitions);
  const aggregates = [];
  columns.forEach((column, index) => {
    const fieldIdentifier = column.field_identifier;
    const kind =
      column.field_type === 'system'
        ? getSystemFieldType(fieldIdentifier)
        : definitions.get(String(fieldIdentifier))?.field_type;
    if (kind === 'number' || kind === 'duration' || kind === 'money') {
      aggregates.push({ column, index, kind, fieldIdentifier });
    }
  });
  return aggregates;
}

export function formatListAggregate(kind, amounts, locale, numberFormatter) {
  if (!amounts?.length) return '-';
  if (kind === 'duration') return durationToString(Number(amounts[0].amount), { withDays: true });
  if (kind === 'money') {
    return amounts.map(({ amount, currency }) => formatMoney(amount, currency, locale)).join(' + ');
  }
  const amount = amounts[0].amount;
  const digits = amount.split('.')[1]?.length ?? 0;
  if (digits > 100) return amount;
  if (digits > 20) {
    return new Intl.NumberFormat(locale, { maximumFractionDigits: digits }).format(amount);
  }
  return numberFormatter.format(amount);
}
