const CLOSED_STATUSES = new Set(['completed', 'cancelled']);
const MERGE_DISTANCE = 20;
const LABEL_GAP = 12;
const MAX_MARKER_WIDTH = 200;

/** @param {any} milestone */
export function isClosedMilestone(milestone) {
  return CLOSED_STATUSES.has(milestone.status);
}

/**
 * @param {any[]} milestones
 * @param {boolean} showClosed
 * @returns {any[]}
 */
export function datedMilestones(milestones, showClosed) {
  const byId = new Map();
  for (const milestone of milestones) {
    if (!milestone?.target_date || (!showClosed && isClosedMilestone(milestone))) continue;
    byId.set(milestone.id, milestone);
  }
  return [...byId.values()].sort(
    (a, b) => a.target_date.localeCompare(b.target_date) || a.name.localeCompare(b.name)
  );
}

/**
 * @param {any[]} milestones
 * @param {(milestone: any) => number} getLeft
 * @returns {{ key: string, left: number, width: number, milestones: any[] }[]}
 */
export function groupMilestoneMarkers(milestones, getLeft) {
  const groups = [];
  for (const milestone of milestones) {
    const left = getLeft(milestone);
    const previous = groups.at(-1);
    if (previous && left - previous.left < MERGE_DISTANCE) previous.milestones.push(milestone);
    else groups.push({ left, milestones: [milestone] });
  }
  return groups.map((group, index) => ({
    ...group,
    key: String(group.milestones[0].id),
    width: Math.min(
      (groups[index + 1]?.left ?? Number.POSITIVE_INFINITY) - group.left - LABEL_GAP,
      MAX_MARKER_WIDTH
    ),
  }));
}
