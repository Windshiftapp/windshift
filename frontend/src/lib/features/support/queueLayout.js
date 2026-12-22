/**
 * @typedef {{ builtin?: boolean, key?: string, id?: number, group_id?: number | null, group_name?: string }} QueueEntry
 * @typedef {{ id: number, name: string, color?: string | null, description?: string, total?: number }} QueueGroup
 * @typedef {{ key: string, kind: string, group: QueueGroup | null, queues: QueueEntry[] }} QueueSection
 */

export const BUILTIN_SECTION = 'builtin';
export const UNGROUPED_SECTION = 'ungrouped';

/**
 * Built-in presets are addressed by their stable key; custom queues by id.
 * @param {QueueEntry} entry
 * @returns {string}
 */
export function queueRef(entry) {
  return entry.builtin ? entry.key : String(entry.id);
}

/**
 * Preference key of a favorite queue, stable across renames.
 * @param {QueueEntry} entry
 * @returns {string}
 */
export function favoriteKey(entry) {
  return entry.builtin ? `builtin:${entry.key}` : `queue:${entry.id}`;
}

/**
 * @param {number} groupId
 * @returns {string}
 */
export function groupSectionKey(groupId) {
  return `group:${groupId}`;
}

/**
 * Split the panel into sections. Every group gets a section, even an empty
 * one, so queues can be dropped into it. The server returns the queues in
 * panel order: ungrouped built-ins, each group in order, ungrouped custom queues.
 * @param {QueueGroup[]} groups
 * @param {QueueEntry[]} queues
 * @returns {QueueSection[]}
 */
export function buildSections(groups, queues) {
  const byGroup = new Map(groups.map((group) => [group.id, []]));
  const builtin = [];
  const ungrouped = [];
  for (const entry of queues) {
    if (entry.group_id != null && byGroup.has(entry.group_id)) {
      byGroup.get(entry.group_id).push(entry);
    } else if (entry.builtin) {
      builtin.push(entry);
    } else {
      ungrouped.push(entry);
    }
  }
  return [
    { key: BUILTIN_SECTION, kind: BUILTIN_SECTION, group: null, queues: builtin },
    ...groups.map((group) => ({
      key: groupSectionKey(group.id),
      kind: 'group',
      group,
      queues: byGroup.get(group.id),
    })),
    { key: UNGROUPED_SECTION, kind: UNGROUPED_SECTION, group: null, queues: ungrouped },
  ];
}

/**
 * Ungrouped built-ins and ungrouped custom queues are listed apart, so a
 * built-in only leaves a group for the built-in section and a custom queue
 * only for the ungrouped one. Groups take either.
 * @param {QueueEntry} entry
 * @param {QueueSection} section
 * @returns {boolean}
 */
export function canPlace(entry, section) {
  if (section.kind === 'group') return true;
  return section.kind === BUILTIN_SECTION ? entry.builtin : !entry.builtin;
}

/**
 * The section that ungrouped `entry` belongs to.
 * @param {QueueEntry} entry
 * @returns {string}
 */
export function homeSectionKey(entry) {
  return entry.builtin ? BUILTIN_SECTION : UNGROUPED_SECTION;
}

/**
 * Move one queue to `index` in the target section. Returns new sections, or
 * null when the move is not allowed or changes nothing.
 * @param {QueueSection[]} sections
 * @param {unknown} ref
 * @param {string} targetKey
 * @param {number} index
 * @returns {QueueSection[] | null}
 */
export function moveQueue(sections, ref, targetKey, index) {
  const sourceIndex = sections.findIndex((section) =>
    section.queues.some((q) => queueRef(q) === ref)
  );
  const target = sections.find((section) => section.key === targetKey);
  if (sourceIndex < 0 || !target) return null;
  const entry = sections[sourceIndex].queues.find((q) => queueRef(q) === ref);
  if (!canPlace(entry, target)) return null;

  const next = sections.map((section) => ({
    ...section,
    queues: section.queues.filter((q) => q !== entry),
  }));
  const destination = next.find((section) => section.key === targetKey);
  const oldIndex = sections[sourceIndex].queues.indexOf(entry);
  const sameSection = sections[sourceIndex].key === targetKey;
  const requested = Math.max(0, Math.min(index, destination.queues.length + 1));
  const shiftedByRemoval = sameSection && oldIndex < requested ? requested - 1 : requested;
  const insertAt = Math.min(shiftedByRemoval, destination.queues.length);
  if (sameSection && oldIndex === insertAt) return null;
  destination.queues.splice(insertAt, 0, entry);
  return next;
}

/**
 * Move a group before or after another group.
 * @param {QueueSection[]} sections
 * @param {number} groupId
 * @param {number} targetGroupId
 * @param {string | null} edge
 * @returns {QueueSection[] | null}
 */
export function moveGroup(sections, groupId, targetGroupId, edge) {
  if (groupId === targetGroupId) return null;
  const moving = sections.find((section) => section.group?.id === groupId);
  if (!moving) return null;
  const rest = sections.filter((section) => section !== moving);
  const targetIndex = rest.findIndex((section) => section.group?.id === targetGroupId);
  if (targetIndex < 0) return null;
  rest.splice(edge === 'bottom' ? targetIndex + 1 : targetIndex, 0, moving);
  const changed = rest.some((section, i) => section !== sections[i]);
  return changed ? rest : null;
}

/**
 * Move a group one step up or down among the groups.
 * @param {QueueSection[]} sections
 * @param {number} groupId
 * @param {number} direction
 * @returns {QueueSection[] | null}
 */
export function shiftGroup(sections, groupId, direction) {
  const groupSections = sections.filter((section) => section.kind === 'group');
  const index = groupSections.findIndex((section) => section.group.id === groupId);
  const neighbour = groupSections[index + direction];
  if (index < 0 || !neighbour) return null;
  return moveGroup(sections, groupId, neighbour.group.id, direction > 0 ? 'bottom' : 'top');
}

/**
 * Move a queue one step up or down inside its own section.
 * @param {QueueSection[]} sections
 * @param {string} ref
 * @param {number} direction
 * @returns {QueueSection[] | null}
 */
export function shiftQueue(sections, ref, direction) {
  const section = sections.find((s) => s.queues.some((q) => queueRef(q) === ref));
  if (!section) return null;
  const index = section.queues.findIndex((q) => queueRef(q) === ref);
  const target = index + direction;
  if (target < 0 || target >= section.queues.length) return null;
  return moveQueue(sections, ref, section.key, direction > 0 ? target + 1 : target);
}

/**
 * Move a queue to the end of a group, or out of its group with null.
 * @param {QueueSection[]} sections
 * @param {QueueEntry} entry
 * @param {number | null} groupId
 * @returns {QueueSection[] | null}
 */
export function moveQueueToGroup(sections, entry, groupId) {
  const targetKey = groupId == null ? homeSectionKey(entry) : groupSectionKey(groupId);
  const target = sections.find((section) => section.key === targetKey);
  if (!target) return null;
  return moveQueue(sections, queueRef(entry), targetKey, target.queues.length);
}

/**
 * @param {QueueEntry} entry
 * @returns {{ key: string } | { id: number }}
 */
function layoutRef(entry) {
  return entry.builtin ? { key: entry.key } : { id: entry.id };
}

/**
 * The PUT .../queues/layout body for an arrangement of sections. Ungrouped
 * built-ins come first so an untouched preset keeps its catalog position and
 * stays virtual on the server.
 * @param {QueueSection[]} sections
 * @returns {{ groups: { id: number, queues: object[] }[], ungrouped: object[] }}
 */
export function layoutPayload(sections) {
  const groups = [];
  const builtin = [];
  const ungrouped = [];
  for (const section of sections) {
    if (section.kind === 'group') {
      groups.push({ id: section.group.id, queues: section.queues.map(layoutRef) });
    } else if (section.kind === BUILTIN_SECTION) {
      builtin.push(...section.queues.map(layoutRef));
    } else {
      ungrouped.push(...section.queues.map(layoutRef));
    }
  }
  return { groups, ungrouped: [...builtin, ...ungrouped] };
}

/**
 * Flatten sections back into groups and queues so the panel can show a move
 * before the server confirms it.
 * @param {QueueSection[]} sections
 * @returns {{ groups: QueueGroup[], queues: QueueEntry[] }}
 */
export function applySections(sections) {
  const groups = [];
  const queues = [];
  for (const section of sections) {
    if (section.kind === 'group') {
      groups.push(section.group);
      for (const entry of section.queues) {
        queues.push({ ...entry, group_id: section.group.id, group_name: section.group.name });
      }
    } else {
      for (const entry of section.queues) {
        queues.push({ ...entry, group_id: null, group_name: undefined });
      }
    }
  }
  return { groups, queues };
}
