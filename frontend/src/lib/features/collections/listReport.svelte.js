import { untrack } from 'svelte';
import { items } from '../../api/items.js';
import { surfaceError } from '../../stores/toasts.svelte.js';
import { runWithConcurrency } from '../../utils/concurrency.js';

const PAGE_SIZE = 50;

function loadedIds(groups) {
  return new Set(groups.flatMap((group) => group.items.map((item) => item.id)));
}

async function continuation({ filters, signal }, group) {
  const response = await items.groups(
    { ...filters, sum: undefined, group_key: group.key, item_offset: group.items.length },
    { signal }
  );
  const next = response.groups[0];
  if (next?.key !== group.key || next.count !== group.count || !next.items.length) return null;
  return next.items;
}

async function restoreContinuations(request, groups) {
  const { depths, signal } = request;
  const expanded = groups.filter((group) => depths.get(group.key) > group.items.length);
  const loaded = loadedIds(groups);
  const results = await runWithConcurrency(expanded, async (group) => {
    const target = Math.min(depths.get(group.key), group.count);
    while (!signal.aborted && group.items.length < target) {
      const rows = await continuation(request, group);
      if (signal.aborted || !rows || rows.some((item) => loaded.has(item.id))) break;
      for (const item of rows) {
        if (group.items.length === target) break;
        loaded.add(item.id);
        group.items.push(item);
      }
    }
  });
  const failed = results.find((entry) => !entry.ok);
  if (failed) throw failed.error;
  request.depths = new Map(expanded.map((group) => [group.key, group.items.length]));
}

export function useListReport(getQuery, getRevision) {
  let result = $state.raw(null);
  let error = $state(false);
  let loading = $state(false);
  let pending = $state.raw(new Set());
  let page = $state(1);
  let retry = $state(0);
  let settledSearch = $state('');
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
    const samePage = !reset && nextPage === session?.page;
    const depths = samePage ? session.depths : new Map();
    const sameScope =
      !reset ||
      !session?.filters ||
      Boolean(
        filters &&
          session.filters.collection_id === filters.collection_id &&
          session.filters.workspace_id === filters.workspace_id &&
          session.filters.sub_ql === filters.sub_ql &&
          session.filters.group_by === filters.group_by &&
          session.filters.sum === filters.sum
      );
    if (!samePage && !sameScope && filters) {
      result = null;
      settledSearch = '';
    }
    pending = new Set();
    error = false;
    loading = Boolean(filters);
    const controller = new AbortController();
    session = {
      key,
      page: nextPage,
      filters,
      signal: controller.signal,
      revision,
      attempt,
      depths,
    };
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
      if (request.depths.size) await restoreContinuations(request, response.groups);
      if (!signal.aborted) {
        result = response;
        settledSearch = request.filters.search ?? '';
      }
    } catch (cause) {
      if (signal.aborted) return;
      result = null;
      settledSearch = '';
      error = true;
      surfaceError(cause, { context: 'List totals', silent: true });
    } finally {
      if (!signal.aborted) loading = false;
    }
  }

  async function loadMore(group) {
    if (loading || pending.has(group.key) || !session) return;
    const { signal, depths } = session;
    pending = new Set(pending).add(group.key);
    try {
      const rows = await continuation(session, group);
      if (signal.aborted) return;
      const loaded = loadedIds(result.groups);
      if (!rows || rows.some((item) => loaded.has(item.id))) {
        retry++;
        return;
      }
      const expanded = { ...group, items: [...group.items, ...rows] };
      depths.set(group.key, expanded.items.length);
      result = {
        ...result,
        groups: result.groups.map((entry) => (entry.key === group.key ? expanded : entry)),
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
    get settledSearch() {
      return settledSearch;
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
