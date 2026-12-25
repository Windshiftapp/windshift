import { objectDisplayName } from '../../utils/systemLabels.js';
import { buildDisplayColumns } from './boardColumns.js';

export function buildBulkMoveTargets(boardConfig, statuses) {
  return buildDisplayColumns(boardConfig, statuses)
    .filter((column) => column.status_ids?.length > 0)
    .map((column) => ({
      id: column.id,
      statusId: column.status_ids[0],
      title: objectDisplayName(column, 'status'),
      color: column.color,
    }));
}
