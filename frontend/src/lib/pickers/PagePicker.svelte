<script>
  import { BasePicker } from '.';
  import { createAsyncLoader } from '../composables';
  import { pages as pagesApi } from '../api/pages.js';
  import FileText from '@lucide/svelte/icons/file-text';
  import Plus from '@lucide/svelte/icons/plus';
  import { onDestroy, untrack } from 'svelte';
  import { t } from '../stores/i18n.svelte.js';

  let {
    value = $bindable(null),
    workspaceId,
    id = 'page-picker',
    placeholder = '',
    ariaLabel = undefined,
    children = null,
    disabled = false,
    allowClear = true,
    class: className = '',
    inputTestid = undefined,
    optionTestid = null,
    onSelect = () => {},
    onCancel = () => {},
    onCreate = null,
  } = $props();

  const resolvedPlaceholder = $derived(placeholder || t('pickers.searchPages'));

  let searchQuery = $state('');

  // Server-side title-substring search. The picker leaves the menu empty
  // until the user types — workspaces with many pages would otherwise pay
  // the full tree-fetch on every open.
  const pages = createAsyncLoader(async () => {
    if (!workspaceId) return [];
    const q = (searchQuery || '').trim();
    if (q.length < 1) return [];
    const result = await pagesApi.searchPages(workspaceId, q, { limit: 20 });
    const items = result?.results ?? (Array.isArray(result) ? result : []);
    return items;
  });
  onDestroy(() => pages.dispose());

  $effect(() => {
    if (workspaceId) {
      const _ = [workspaceId, searchQuery];
      untrack(() => pages.load());
    }
  });

  function handleSearchChange(query) {
    searchQuery = query;
  }
</script>

{#snippet createFooter({ searchQuery: title })}
  <button
    type="button"
    data-testid="page-create-option"
    class="w-full px-4 py-3 flex items-center gap-2 text-sm text-left cursor-pointer transition-colors hover:bg-ds-background-neutral-hovered"
    style="color: var(--ds-interactive);"
    onclick={() => onCreate(title)}
  >
    <Plus class="w-4 h-4 flex-shrink-0" />
    <span class="truncate">
      {title ? t('pickers.createItem', { value: title }) : t('pages.createPage')}
    </span>
  </button>
{/snippet}

<BasePicker
  {id}
  bind:value
  items={pages.data || []}
  loading={pages.loading}
  error={pages.error}
  placeholder={resolvedPlaceholder}
  searchPlaceholder={resolvedPlaceholder}
  {ariaLabel}
  {children}
  showUnassigned={!!children && allowClear && value != null}
  unassignedLabel={t('pages.moveRoot')}
  searchTestid={inputTestid}
  {disabled}
  {allowClear}
  class={className}
  serverSearch
  {inputTestid}
  {optionTestid}
  onSearchChange={handleSearchChange}
  getValue={(page) => page?.id}
  getLabel={(page) => page?.title ?? ''}
  {onSelect}
  {onCancel}
  emptyMessage={t('pickers.startTypingToSearch')}
  footer={onCreate ? createFooter : null}
  keepOpenOnFooterTab={!!onCreate}
>
  {#snippet itemSnippet({ item: page })}
    <div class="flex items-center gap-3 flex-1 min-w-0">
      <div
        class="w-6 h-6 rounded flex items-center justify-center flex-shrink-0"
        style="background: var(--ds-background-neutral);"
      >
        <FileText size={14} style="color: var(--ds-text-subtle);" />
      </div>
      <div class="flex flex-col min-w-0 flex-1">
        <span class="truncate">{page.title || t('pages.untitled')}</span>
      </div>
    </div>
  {/snippet}

  {#snippet noResultsSnippet({ searchQuery: sq })}
    <div class="px-4 py-4 text-center text-sm" style="color: var(--ds-text-subtle);">
      {t('pickers.noResultsFor', { query: sq })}
    </div>
  {/snippet}
</BasePicker>
