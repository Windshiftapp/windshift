/**
 * Parse custom field options from the canonical ID-based format or a legacy label array.
 * Canonical format: {"next_id": 5, "items": [{"id": 1, "label": "Critical"}, ...]}
 * @param {string|object|null|undefined} options - JSON options or their decoded v2 representation
 * @returns {{ nextId: number, items: Array<{id: number, label: string, parent_id?: number}>, requireChild?: boolean }}
 */
export function parseFieldOptions(options) {
  if (!options) return { nextId: 1, items: [] };

  try {
    const parsed = fieldOptionsObject(options);

    if (Array.isArray(parsed) && parsed.every((label) => typeof label === 'string')) {
      return {
        nextId: parsed.length + 1,
        items: parsed.map((label, index) => ({ id: index + 1, label })),
      };
    }

    if (parsed && typeof parsed === 'object' && parsed.next_id && Array.isArray(parsed.items)) {
      return {
        nextId: parsed.next_id,
        items: parsed.items.map((item) =>
          item.parent_id
            ? { id: item.id, label: item.label, parent_id: item.parent_id }
            : { id: item.id, label: item.label }
        ),
        requireChild: parsed.require_child === true,
      };
    }
  } catch {
    // ignore parse errors
  }

  return { nextId: 1, items: [] };
}

export function fieldOptionsObject(options) {
  if (!options) return {};
  return typeof options === 'string' ? JSON.parse(options) : options;
}

/**
 * Resolve a single option ID to its label.
 * @param {string|null|undefined} optionsStr - JSON string of options
 * @param {number|string} value - Option ID (numeric)
 * @returns {string} The label, or the value cast to string if not found
 */
export function resolveOptionLabel(optionsStr, value) {
  if (value === null || value === undefined || value === '') return '';

  const { items } = parseFieldOptions(optionsStr);

  const numId = typeof value === 'number' ? value : parseInt(value, 10);
  if (!Number.isNaN(numId)) {
    const found = items.find((item) => item.id === numId);
    if (found) return optionPathLabel(items, found);
  }

  return String(value);
}

export const CASCADING_PATH_SEPARATOR = ' › ';

/**
 * @param {Array<{id: number, label: string, parent_id?: number}>} items
 * @param {{id: number, label: string, parent_id?: number}} option
 * @returns {string} The option label, prefixed by its parent label for a cascading child.
 */
export function optionPathLabel(items, option) {
  if (!option.parent_id) return option.label;
  const parent = items.find((item) => item.id === option.parent_id);
  return parent ? `${parent.label}${CASCADING_PATH_SEPARATOR}${option.label}` : option.label;
}

/**
 * @param {Array<{id: number, label: string, parent_id?: number}>} items
 * @returns {Array<{id: number, label: string}>} Top-level options of a cascading select.
 */
export function cascadingParentOptions(items) {
  return items.filter((item) => !item.parent_id);
}

/**
 * @param {Array<{id: number, label: string, parent_id?: number}>} items
 * @param {number|null|undefined} parentId
 * @returns {Array<{id: number, label: string, parent_id?: number}>} Child options of the parent.
 */
export function cascadingChildOptions(items, parentId) {
  if (!parentId) return [];
  return items.filter((item) => item.parent_id === parentId);
}

/**
 * @param {Array<{id: number, label: string, parent_id?: number}>} items
 * @param {number|string|null|undefined} value - Stored option id
 * @returns {{ parentId: number|null, childId: number|null }}
 */
export function splitCascadingValue(items, value) {
  const numId = typeof value === 'number' ? value : parseInt(value, 10);
  const option = Number.isNaN(numId) ? undefined : items.find((item) => item.id === numId);
  if (!option) return { parentId: null, childId: null };
  if (option.parent_id) return { parentId: option.parent_id, childId: option.id };
  return { parentId: option.id, childId: null };
}

/**
 * @param {Array<{id: number, label: string, parent_id?: number}>} items
 * @param {Array<number|string>} selectedIds - Option ids picked in a filter
 * @returns {number[]} The ids plus the children of every picked parent.
 */
export function expandCascadingSelection(items, selectedIds) {
  const ids = new Set(selectedIds.map((id) => Number(id)).filter((id) => !Number.isNaN(id)));
  for (const item of items) {
    if (item.parent_id && ids.has(item.parent_id)) ids.add(item.id);
  }
  return [...ids];
}

/**
 * Resolve multiple option IDs/values to labels.
 * @param {string|null|undefined} optionsStr - JSON string of options
 * @param {Array<number|string>} values - Array of option IDs
 * @returns {string[]} Array of resolved labels
 */
export function resolveOptionLabels(optionsStr, values) {
  if (!Array.isArray(values)) return [];
  return values.map((v) => resolveOptionLabel(optionsStr, v));
}

/**
 * Serialize option items back to the new JSON format for saving.
 * @param {number} nextId
 * @param {Array<{id: number, label: string, parent_id?: number}>} items
 * @param {boolean} [requireChild] - Cascading selects only
 * @returns {string} JSON string
 */
export function serializeOptions(nextId, items, requireChild = false) {
  return JSON.stringify(
    requireChild ? { next_id: nextId, items, require_child: true } : { next_id: nextId, items }
  );
}
