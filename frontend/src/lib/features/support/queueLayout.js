// Pure helpers for the support queue panel. The server returns the queues
// already in panel order: ungrouped built-in presets, then each group in
// order, then the ungrouped custom queues. The panel works on that order as a
// list of sections and sends the whole arrangement back as one layout.

export const BUILTIN_SECTION = 'builtin';
export const UNGROUPED_SECTION = 'ungrouped';

/** Built-in presets are addressed by their stable key; custom queues by id. */
export function queueRef(entry) {
  return entry.builtin ? entry.key : String(entry.id);
}

/** Preference key of a favorite queue, stable across renames. */
export function favoriteKey(entry) {
  return entry.builtin ? `builtin:${entry.key}` : `queue:${entry.id}`;
}

export function groupSectionKey(groupId) {
  return `group:${groupId}`;
}

/**
 * Split the panel into sections. Every group gets a section, even an empty
 * one, so queues can be dropped into it.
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
 */
export function canPlace(entry, section) {
  if (section.kind === 'group') return true;
  return section.kind === BUILTIN_SECTION ? entry.builtin : !entry.builtin;
}

/** The section that ungrouped `entry` belongs to. */
export function homeSectionKey(entry) {
  return entry.builtin ? BUILTIN_SECTION : UNGROUPED_SECTION;
}

/**
 * Move one queue to `index` in the target section. Returns new sections, or
 * null when the move is not allowed or changes nothing.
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
  let insertAt = Math.max(0, Math.min(index, destination.queues.length + 1));
  // Removing the entry first shifts later positions of the same section.
  if (sections[sourceIndex].key === targetKey && oldIndex < insertAt) insertAt -= 1;
  insertAt = Math.min(insertAt, destination.queues.length);
  if (sections[sourceIndex].key === targetKey && oldIndex === insertAt) return null;
  destination.queues.splice(insertAt, 0, entry);
  return next;
}

/** Move a group before or after another group. */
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

/** Move a group one step up or down among the groups. */
export function shiftGroup(sections, groupId, direction) {
  const groupSections = sections.filter((section) => section.kind === 'group');
  const index = groupSections.findIndex((section) => section.group.id === groupId);
  const neighbour = groupSections[index + direction];
  if (index < 0 || !neighbour) return null;
  return moveGroup(sections, groupId, neighbour.group.id, direction > 0 ? 'bottom' : 'top');
}

/** Move a queue one step up or down inside its own section. */
export function shiftQueue(sections, ref, direction) {
  const section = sections.find((s) => s.queues.some((q) => queueRef(q) === ref));
  if (!section) return null;
  const index = section.queues.findIndex((q) => queueRef(q) === ref);
  const target = index + direction;
  if (target < 0 || target >= section.queues.length) return null;
  return moveQueue(sections, ref, section.key, direction > 0 ? target + 1 : target);
}

/** Move a queue to the end of a group, or out of its group with null. */
export function moveQueueToGroup(sections, entry, groupId) {
  const targetKey = groupId == null ? homeSectionKey(entry) : groupSectionKey(groupId);
  const target = sections.find((section) => section.key === targetKey);
  if (!target) return null;
  return moveQueue(sections, queueRef(entry), targetKey, target.queues.length);
}

function layoutRef(entry) {
  return entry.builtin ? { key: entry.key } : { id: entry.id };
}

/** The PUT .../queues/layout body for an arrangement of sections. */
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
  // Ungrouped built-ins come first so an untouched preset keeps its catalog
  // position and stays virtual on the server.
  return { groups, ungrouped: [...builtin, ...ungrouped] };
}

/**
 * Flatten sections back into groups and queues so the panel can show a move
 * before the server confirms it.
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
