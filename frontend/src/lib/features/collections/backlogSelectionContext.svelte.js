import { getContext, setContext } from 'svelte';

const BACKLOG_SELECTION_CONTEXT = Symbol('backlog-selection');

/**
 * Share the mounted backlog's selection instance with its rows.
 *
 * The selection belongs to one CollectionBacklog instance, so a context keeps
 * rows from forwarding selection mode, ids, and callbacks through every
 * iteration section. Rows read the same instance the toolbar uses, and it is
 * discarded with the view.
 *
 * @param {ReturnType<typeof import('../../composables/useItemBulkSelection.svelte.js').useItemBulkSelection>} selection
 */
export function provideBacklogSelection(selection) {
  setContext(BACKLOG_SELECTION_CONTEXT, selection);
}

export function useBacklogSelection() {
  return getContext(BACKLOG_SELECTION_CONTEXT) ?? null;
}
