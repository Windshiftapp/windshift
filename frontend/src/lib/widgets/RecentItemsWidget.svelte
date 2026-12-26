<script>
  import { onDestroy } from 'svelte';
  import Clock from '@lucide/svelte/icons/clock';
  import { items as itemsApi } from '../api/items.js';
  import { createAsyncLoader } from '../composables/createAsyncLoader.svelte.js';
  import { formatRelativeCompact } from '../utils/dateFormatter.js';
  import WidgetState from './WidgetState.svelte';
  import ItemKey from '../components/ItemKey.svelte';
  import Link from '../components/Link.svelte';
  import { itemModalStore } from '../stores/itemModalStore.svelte.js';
  import { t } from '../stores/i18n.svelte.js';

  let { workspaceId = null, collectionFilter = null, maxItems = 10 } = $props();

  let retry = $state(0);
  let activeController = null;

  const itemsLoader = createAsyncLoader(async () => {
    try {
      const response = await itemsApi.getAll({
        workspace_id: workspaceId,
        ql: collectionFilter?.trim(),
        sort: '-updated_at',
        limit: maxItems,
        fields: 'summary',
      }, { signal: activeController.signal });
      return response.data ?? [];
    } catch (error) {
      if (error?.name === 'AbortError' && !activeController?.signal.aborted) {
        throw new Error(error.message || 'Request canceled');
      }
      throw error;
    }
  });

  const items = $derived(workspaceId ? itemsLoader.data : []);
  const loading = $derived(Boolean(workspaceId) && itemsLoader.loading);
  const error = $derived(
    workspaceId && itemsLoader.error ? t('widgets.recentItems.loadError') : null
  );

  onDestroy(() => itemsLoader.dispose());

  $effect(() => {
    void retry;
    void collectionFilter;
    void maxItems;
    activeController?.abort();
    activeController = null;
    if (!workspaceId) return;
    const controller = new AbortController();
    activeController = controller;
    void itemsLoader.refetch();
    return () => controller.abort();
  });
</script>

<WidgetState
  {loading}
  {error}
  isEmpty={items.length === 0}
  loadingText={t('widgets.recentItems.loadingText')}
  emptyIcon={Clock}
  emptyTitle={t('widgets.recentItems.emptyTitle')}
  emptySubtitle={t('workspaceDashboard.widgets.recentItems.description')}
  onRetry={() => retry++}
>
  {#snippet children()}
    <div class="flex flex-col rounded-xl border recent-items-list" style="border-color: var(--ds-border);" data-testid="recent-items-widget">
      {#each items as item (item.id)}
        <Link
          data-testid="recent-items-row"
          class="flex items-center gap-3 px-4 py-3 transition recent-item-row"
          href={`/workspaces/${item.workspace_id}/items/${item.id}`}
          onClick={(event) => {
            event.preventDefault();
            itemModalStore.open(item.id, item.workspace_id);
          }}
        >
          <div class="flex-shrink-0">
            <div class="rounded-full bg-ds-accent-blue-subtle text-ds-accent-blue p-2">
              <Clock class="h-4 w-4" />
            </div>
          </div>
          <div class="min-w-0 flex-1">
            <p class="truncate text-sm" dir="auto" style="color: var(--ds-text);">{item.title}</p>
            <p class="text-xs">
              <ItemKey item={item} clickable={false} />
            </p>
          </div>
          <div class="text-xs" style="color: var(--ds-text-subtlest);">
            {formatRelativeCompact(item.updated_at)}
          </div>
        </Link>
      {/each}
    </div>
  {/snippet}
</WidgetState>

<style>
  .recent-items-list > :not(:last-child) {
    border-bottom: 1px solid var(--ds-border);
  }
  :global(.recent-item-row):hover {
    background-color: var(--ds-background-neutral-hovered);
  }
</style>
