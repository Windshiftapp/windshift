import { formatItemKey } from '../../utils/itemKey.js';

/**
 * Plain-text release notes for a milestone: its name and one line per work
 * item, in the order the milestone page lists them.
 *
 * @param {{
 *   milestone_name: string,
 *   status_breakdown?: Array<{ category_name: string }>,
 *   items_by_category?: Record<string, Array<{ title: string, workspace_key: string, item_number: number }>>,
 * }} progress
 * @returns {string}
 */
export function milestoneReleaseNotes(progress) {
  const items = (progress.status_breakdown ?? []).flatMap(
    ({ category_name: name }) => progress.items_by_category?.[name] ?? []
  );
  const lines = items.map(
    ({ title, workspace_key, item_number }) =>
      `- ${title} (${formatItemKey({ workspace_key, workspace_item_number: item_number })})`
  );
  return [progress.milestone_name, '', ...lines].join('\n');
}
