const STATUS_PRIORITY = { active: 0, planned: 1, completed: 2, cancelled: 3 };
const UNKNOWN_STATUS_PRIORITY = 9;
const NEWEST_FIRST_STATUSES = new Set(['completed', 'cancelled']);

function statusPriority(iteration) {
  return STATUS_PRIORITY[iteration?.status] ?? UNKNOWN_STATUS_PRIORITY;
}

function startDate(iteration) {
  return String(iteration?.start_date ?? '');
}

function compareDatesThenIds(a, b) {
  const dateA = startDate(a);
  const dateB = startDate(b);
  if (dateA !== dateB) return dateA < dateB ? -1 : 1;
  return (a?.id ?? 0) - (b?.id ?? 0);
}

function compareIterations(a, b) {
  const statusDelta = statusPriority(a) - statusPriority(b);
  if (statusDelta !== 0) return statusDelta;
  const undatedDelta = Number(!startDate(a)) - Number(!startDate(b));
  if (undatedDelta !== 0) return undatedDelta;
  return NEWEST_FIRST_STATUSES.has(a?.status)
    ? compareDatesThenIds(b, a)
    : compareDatesThenIds(a, b);
}

/**
 * Active first, then planned soonest first, then completed and cancelled
 * newest first. Iterations without a start date go last in their status.
 * @template {{ id?: number, status?: string, start_date?: string | null }} T
 * @param {T[]} iterations
 * @returns {T[]}
 */
export function sortIterations(iterations) {
  return [...iterations].sort(compareIterations);
}
