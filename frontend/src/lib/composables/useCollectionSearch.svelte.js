import { onDestroy } from 'svelte';
import { normalizeCollectionSearchTerm } from '../features/collections/collectionFilters.js';
import { collectionStore } from '../stores/collectionContext.svelte.js';

const DEBOUNCE_MS = 250;

const collectionItemsSource = {
  items: () => collectionStore.items,
  hasMore: () => collectionStore.itemsHasMore,
  loadingMore: () => collectionStore.itemsLoadingMore || collectionStore.boardBackgroundLoading,
  remainingCount: () => collectionStore.itemsRemainingCount,
};

/**
 * Server-side search shared by the collection views (board, list, backlog).
 *
 * The caller owns the input value; this composable debounces it into
 * `collectionStore.runSearch` and exposes the scoped result set alongside the
 * normal (unsearched) pagination, so a view renders the same shape whether or
 * not a query is active.
 *
 * @param {() => string} getScopeKey Identifies workspace/collection/sub-filter.
 *   Changing it restarts the search so a response for a stale scope never wins.
 * @param {{ items: () => any[], hasMore: () => boolean, loadingMore: () => boolean,
 *   remainingCount: () => number }} [source] The unsearched set shown while no
 *   query is active. Defaults to the board/list items.
 * @param {() => boolean} [loadRows] A grouped list loads its own matching rows.
 */
export function useCollectionSearch(
  getScopeKey,
  source = collectionItemsSource,
  loadRows = () => true
) {
  let query = $state('');
  let debouncing = $state(false);
  let effectId = 0;

  const active = $derived(Boolean(normalizeCollectionSearchTerm(query)));
  const items = $derived(active ? collectionStore.searchItems : source.items());
  const hasMore = $derived(active ? collectionStore.searchHasMore : source.hasMore());
  const loadingMore = $derived(active ? collectionStore.searchLoadingMore : source.loadingMore());
  const remainingCount = $derived(
    active ? collectionStore.searchRemainingCount : source.remainingCount()
  );

  $effect(() => {
    const normalized = normalizeCollectionSearchTerm(query);
    const scope = getScopeKey();
    const fetchRows = loadRows();
    const id = ++effectId;
    collectionStore.clearSearch();

    if (!normalized) {
      debouncing = false;
      return;
    }

    debouncing = true;
    const timer = setTimeout(async () => {
      if (fetchRows) await collectionStore.runSearch(normalized);
      if (
        id === effectId &&
        normalized === normalizeCollectionSearchTerm(query) &&
        scope === getScopeKey()
      ) {
        debouncing = false;
      }
    }, DEBOUNCE_MS);

    return () => clearTimeout(timer);
  });

  onDestroy(() => collectionStore.clearSearch());

  return {
    get query() {
      return query;
    },
    set query(value) {
      query = value;
    },
    get active() {
      return active;
    },
    get items() {
      return items;
    },
    get hasMore() {
      return hasMore;
    },
    get loadingMore() {
      return loadingMore;
    },
    get remainingCount() {
      return remainingCount;
    },
    get debouncing() {
      return debouncing;
    },
    loadMore() {
      return collectionStore.loadMoreSearchItems();
    },
  };
}
