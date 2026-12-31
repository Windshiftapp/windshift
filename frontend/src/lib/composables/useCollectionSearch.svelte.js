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
  let lastScope = null;

  const term = $derived(normalizeCollectionSearchTerm(query));
  const active = $derived(Boolean(term));
  const resultTerm = $derived(active ? collectionStore.searchResultTerm : '');
  const items = $derived(
    active ? (resultTerm ? collectionStore.searchItems : source.items()) : source.items()
  );
  const settled = $derived(active && resultTerm === term && !debouncing);
  const hasMore = $derived(
    active ? (settled ? collectionStore.searchHasMore : false) : source.hasMore()
  );
  const loadingMore = $derived(
    active ? (settled ? collectionStore.searchLoadingMore : false) : source.loadingMore()
  );
  const remainingCount = $derived(
    active ? (settled ? collectionStore.searchRemainingCount : 0) : source.remainingCount()
  );

  $effect(() => {
    const normalized = term;
    const scope = getScopeKey();
    const fetchRows = loadRows();
    const id = ++effectId;
    const scopeChanged = lastScope !== null && lastScope !== scope;
    lastScope = scope;

    if (!normalized) {
      collectionStore.clearSearch();
      debouncing = false;
      return;
    }
    if (scopeChanged) collectionStore.clearSearch();
    else collectionStore.cancelSearch();

    debouncing = true;
    const timer = setTimeout(async () => {
      if (fetchRows) await collectionStore.runSearch(normalized);
      if (id === effectId && normalized === term && scope === getScopeKey()) {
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
    get term() {
      return term;
    },
    get resultTerm() {
      return resultTerm;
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
