import { objectDisplayName } from '../../../utils/systemLabels.js';
import { resolveBuiltinField, stripConditionScope } from './fieldNameMapping.js';

const sources = {
  priority_id: 'priorities',
  status_id: 'statuses',
  team_id: 'teams',
  assignee_id: 'users',
  creator_id: 'users',
  item_type_id: 'itemTypes',
  parent_id: 'parents',
  project_id: 'projects',
  time_project_id: 'projects',
  iteration_id: 'iterations',
  milestone_id: 'milestones',
  milestone_ids: 'milestones',
};

const customSources = {
  select: 'options',
  multiselect: 'options',
  cascading_select: 'options',
  user: 'users',
  iteration: 'iterations',
  milestone: 'milestones',
  multi_milestone: 'milestones',
};

export function actionField(config, data) {
  const name = stripConditionScope(String(config?.field_name || ''));
  const customId =
    config?.target === 'custom_field'
      ? config.custom_field_id
      : /^custom_field_(\d+)$/.exec(name)?.[1];
  if (customId) {
    const custom = data.customFields?.items?.find(
      (item) => item.customFieldId === Number(customId)
    );
    const type = custom?.type || config.field_type;
    const source = Object.hasOwn(customSources, type) ? customSources[type] : null;
    const lookup =
      source === 'options'
        ? {
            state: data.customFields?.state,
            items: (custom?.completion?.values || []).map(({ value, label }) => ({
              id: value,
              name: label,
            })),
          }
        : data[source];
    return {
      name,
      customId,
      custom,
      type,
      source,
      lookup,
      multiple: ['multiselect', 'multi_milestone'].includes(type),
    };
  }
  const source = Object.hasOwn(sources, name) ? sources[name] : null;
  const type = resolveBuiltinField(name)?.type;
  return { name, type, source, lookup: data[source], multiple: source === 'milestones' };
}

export function referenceIDs(value, multiple) {
  const raw = String(value ?? '').trim();
  if (!raw || raw.toLowerCase() === 'null') return [];
  let parts = [raw];
  if (multiple) {
    if (raw.startsWith('[')) {
      try {
        parts = JSON.parse(raw);
      } catch {
        return null;
      }
    } else {
      parts = raw.split(',');
    }
  }
  if (
    !Array.isArray(parts) ||
    parts.some(
      (id) =>
        !['string', 'number'].includes(typeof id) ||
        !/^\d+$/.test(String(id).trim()) ||
        !Number.isSafeInteger(Number(id)) ||
        Number(id) <= 0
    )
  )
    return null;
  return [...new Set(parts.map(Number))];
}

export function fieldOptionLabel(source, item, items) {
  if (source === 'parents') return [item.key, item.title].filter(Boolean).join(' · ');
  if (source === 'users') {
    const fullName = (user) => `${user.first_name || ''} ${user.last_name || ''}`.trim();
    const name = fullName(item);
    if (!name) return item.username || item.email;
    const duplicate = items.some((user) => user.id !== item.id && fullName(user) === name);
    return duplicate && item.username ? `${name} (@${item.username})` : name;
  }
  const kind = { priorities: 'priority', statuses: 'status', itemTypes: 'item_type' }[source];
  const name = objectDisplayName(item, kind);
  return items.some((other) => other.id !== item.id && objectDisplayName(other, kind) === name)
    ? `${name} (#${item.id})`
    : name;
}

export function fieldReferenceLabel(field, id, t) {
  const items = field.lookup?.items || [];
  const item = items.find((entry) => entry.id === id);
  if (item) return fieldOptionLabel(field.source, item, items);
  const state = field.lookup?.state === 'loading' ? 'loadingName' : 'unavailableName';
  return `#${id} (${t(`actions.preview.${state}`)})`;
}

export function isCalendarValue(value) {
  if (!value) return true;
  if (!/^\d{4}-\d{2}-\d{2}$/.test(value)) return false;
  const date = new Date(`${value}T00:00:00Z`);
  return Number.isFinite(date.getTime()) && date.toISOString().slice(0, 10) === value;
}

export function fieldValueError(config, field, condition, t, saved = null) {
  const value = String(config?.value ?? '').trim();
  if (condition && ['is_empty', 'is_not_empty'].includes(config.operator)) return '';
  if (
    condition &&
    saved &&
    saved.field_name === config.field_name &&
    saved.operator === config.operator &&
    saved.value === config.value
  )
    return '';
  if (!condition && /\{\{[^{}]*[^\s{}][^{}]*\}\}/.test(value)) return '';
  if (!condition && field.type === 'date' && value.toLowerCase() === 'null') return '';
  if (field.source) {
    const ids = referenceIDs(value, field.multiple && !condition);
    if (!ids || (!ids.length && (condition || field.name === 'status_id'))) {
      return t('actions.config.invalidReference');
    }
  }
  if (field.type === 'date' && !isCalendarValue(value)) {
    return t('actions.config.invalidDate');
  }
  return '';
}
