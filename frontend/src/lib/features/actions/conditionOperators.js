// Condition operator options shared by the asset and workspace action flow
// editors. Keeping them in one place stops the two editors from drifting.
const operatorKeys = {
  eq: 'equals',
  ne: 'notEquals',
  contains: 'contains',
  not_contains: 'notContains',
  starts_with: 'startsWith',
  ends_with: 'endsWith',
  gt: 'greaterThan',
  lt: 'lessThan',
  is_empty: 'isEmpty',
  is_not_empty: 'isNotEmpty',
  matches: 'matches',
};
const assetLabels = [
  'Equals',
  'Not Equals',
  'Contains',
  'Not Contains',
  'Starts With',
  'Ends With',
];
export const conditionOperators = [
  'eq',
  'ne',
  'contains',
  'not_contains',
  'starts_with',
  'ends_with',
].map((value, index) => ({ value, label: assetLabels[index] }));

export function conditionOperatorLabel(operator, t) {
  return Object.hasOwn(operatorKeys, operator)
    ? t(`actions.operators.${operatorKeys[operator]}`)
    : operator;
}

export function workspaceConditionOperators(t, field, current) {
  let operators = ['eq', 'ne', 'contains', 'gt', 'lt'];
  if (field?.source) {
    operators = field.multiple ? ['contains', 'not_contains'] : ['eq', 'ne'];
  } else if (['number', 'duration', 'date'].includes(field?.type)) {
    operators = ['eq', 'ne', 'gt', 'lt'];
  }
  operators.push('is_empty', 'is_not_empty');
  if (current && !operators.includes(current)) operators.push(current);
  return operators.map((value) => ({
    value,
    label: conditionOperatorLabel(value, t),
  }));
}
