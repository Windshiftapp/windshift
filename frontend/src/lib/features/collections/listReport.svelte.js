import { untrack } from 'svelte';
import { items } from '../../api/items.js';
import { surfaceError } from '../../stores/toasts.svelte.js';

const PAGE_SIZE = 50;

export function useListReport(getQuery, getRevision) {
  let result = $state.raw(null);
  let error = $state(false);
  let loading = $state(false);
  let pending = $state.raw(new Set());
  let page = $state(1);
  let retry = $state(0);
  let session = null;
  const query = $derived(getQuery());
  const identity = $derived(JSON.stringify(query));

  $effect(() => {
    const key = identity;
    const filters = query;
    const revision = getRevision();
    const requestedPage = page;
    const attempt = retry;
    const reset = key !== session?.key;
    const nextPage = reset ? 1 : requestedPage;
    if (requestedPage !== nextPage) {
      page = nextPage;
      return;
    }
    if (reset || nextPage !== session?.page) result = null;
    pending = new Set();
    error = false;
    loading = Boolean(filters);
    const controller = new AbortController();
    session = { key, page: nextPage, filters, signal: controller.signal, revision, attempt };
    if (filters) void untrack(() => load(session));
    return () => controller.abort();
  });

  async function load(request) {
    const { signal } = request;
    try {
      const response = await items.groups(
        { ...request.filters, page: request.page, page_size: PAGE_SIZE },
        { signal }
      );
      if (signal.aborted) return;
      const lastPage = Math.max(1, Math.ceil(response.group_count / PAGE_SIZE));
      if (request.page > lastPage) {
        page = lastPage;
        return;
      }
      result = response;
    } catch (cause) {
      if (signal.aborted) return;
      result = null;
      error = true;
      surfaceError(cause, { context: 'List totals', silent: true });
    } finally {
      if (!signal.aborted) loading = false;
    }
  }

  async function loadMore(group) {
    if (loading || pending.has(group.key) || !session) return;
    const { signal, filters } = session;
    pending = new Set(pending).add(group.key);
    try {
      const response = await items.groups(
        { ...filters, sum: undefined, group_key: group.key, item_offset: group.items.length },
        { signal }
      );
      if (signal.aborted) return;
      const next = response.groups[0];
      const loaded = new Set(result.groups.flatMap((entry) => entry.items.map((item) => item.id)));
      if (
        next?.count !== group.count ||
        !next.items.length ||
        next.items.some((item) => loaded.has(item.id))
      ) {
        retry++;
        return;
      }
      result = {
        ...result,
        groups: result.groups.map((entry) =>
          entry.key === group.key ? { ...entry, items: [...entry.items, ...next.items] } : entry
        ),
      };
    } catch (cause) {
      if (!signal.aborted) surfaceError(cause, { context: 'Load more group items' });
    } finally {
      if (!signal.aborted) {
        const remaining = new Set(pending);
        remaining.delete(group.key);
        pending = remaining;
      }
    }
  }

  return {
    get result() {
      return result;
    },
    get error() {
      return error;
    },
    get loading() {
      return loading;
    },
    get page() {
      return page;
    },
    pageSize: PAGE_SIZE,
    setPage(value) {
      page = value;
    },
    retry() {
      retry++;
    },
    loadMore,
    isPending: (key) => pending.has(key),
  };
}
