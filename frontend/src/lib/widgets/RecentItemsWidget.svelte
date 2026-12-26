<script>
  import Clock from '@lucide/svelte/icons/clock';
  import { items as itemsApi } from '../api/items.js';
  import { formatRelativeCompact } from '../utils/dateFormatter.js';
  import WidgetState from './WidgetState.svelte';
  import ItemKey from '../components/ItemKey.svelte';
  import Link from '../components/Link.svelte';
  import { itemModalStore } from '../stores/itemModalStore.svelte.js';
  import { t } from '../stores/i18n.svelte.js';

  let { workspaceId = null, collectionFilter = null, maxItems = 10 } = $props();

  let items = $state([]);
  let loading = $state(false);
  let error = $state(null);
  let retry = $state(0);

  $effect(() => {
    void retry;
    const controller = new AbortController();
    void loadRecentActivity(controller.signal);
    return () => controller.abort();
  });

  async function loadRecentActivity(signal) {
    items = [];
    error = null;
    loading = Boolean(workspaceId);
    if (!workspaceId) return;

    try {
      const response = await itemsApi.getAll({
        workspace_id: workspaceId,
        ql: collectionFilter?.trim(),
        sort: '-updated_at',
        limit: maxItems,
        fields: 'summary',
      }, { signal });
      if (!signal.aborted) items = response.data ?? [];
    } catch (err) {
      if (signal.aborted) return;
      console.error('Failed to load recent items widget:', err);
      error = t('widgets.recentItems.loadError');
    } finally {
      if (!signal.aborted) loading = false;
    }
  }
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
