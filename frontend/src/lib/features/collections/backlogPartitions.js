function combineQL(baseQL, partitionQL) {
  return baseQL ? `(${baseQL}) AND (${partitionQL})` : partitionQL;
}

export function normalizeBacklogIterationIds(iterationIds) {
  return [
    ...new Set((iterationIds || []).map(Number).filter((id) => Number.isInteger(id) && id > 0)),
  ].sort((left, right) => left - right);
}

// Keep unassigned items while excluding items in closed iterations.
export function excludeClosedBacklogIterations(baseQL, hideClosed) {
  return hideClosed
    ? combineQL(
        baseQL,
        'iterationStatus IS NULL OR iterationStatus NOT IN ("completed", "cancelled")'
      )
    : baseQL || undefined;
}

/**
 * Split the backlog into disjoint server-side projections. Visible iteration
 * items are loaded completely; everything else remains in the paginated
 * Backlog section.
 */
export function buildBacklogPartitionQueries(baseQL, iterationIds, hideClosed = false) {
  baseQL = excludeClosedBacklogIterations(baseQL, hideClosed);
  const ids = normalizeBacklogIterationIds(iterationIds);
  if (ids.length === 0) {
    return { iterationQL: null, remainderQL: baseQL || undefined };
  }

  const idList = ids.join(', ');
  return {
    iterationQL: combineQL(baseQL, `iterationId IN (${idList})`),
    remainderQL: combineQL(baseQL, `iterationId IS NULL OR iterationId NOT IN (${idList})`),
  };
}
