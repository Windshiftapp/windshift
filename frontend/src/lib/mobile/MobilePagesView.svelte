<script>
  import { onDestroy, onMount } from 'svelte';
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import House from '@lucide/svelte/icons/house';
  import { navigate } from '../router.js';
  import { workspacesStore } from '../stores/workspaces.svelte.js';
  import { formatRelativeCompact } from '../utils/dateFormatter.js';
  import MobileListState from './MobileListState.svelte';
  import MobileSearchHeader from './MobileSearchHeader.svelte';
  import { fetchWorkspacePageSections } from './mobilePagesData.js';
  import { t } from '../stores/i18n.svelte.js';
  import './mobileGroupedList.css';

  // Knowledge-pages list across every workspace the user belongs to. The
  // desktop page tree is workspace-scoped; on the phone one flat, grouped
  // list plus the filter (and the command palette) is the primary navigation.
  let sections = $state([]);
  let loading = $state(true);
  let errored = $state(false);
  let filter = $state('');
  let loadSeq = 0;
  let loadController = null;

  const trimmedFilter = $derived(filter.trim().toLowerCase());

  const visibleSections = $derived(
    !trimmedFilter
      ? sections
      : sections
          .map((s) => ({
            ...s,
            pages: s.pages.filter((p) => p.title?.toLowerCase().includes(trimmedFilter)),
          }))
          .filter((s) => s.pages.length > 0),
  );

  function openPage(workspaceId, pageId) {
    navigate(`/m/pages/${workspaceId}/${pageId}`);
  }

  async function load() {
    const seq = ++loadSeq;
    // Supersede any in-flight load so a stale response cannot overwrite the
    // current one and its queued requests are cancelled.
    loadController?.abort();
    const ac = new AbortController();
    loadController = ac;
    loading = true;
    errored = false;
    try {
      await workspacesStore.load();
      if (ac.signal.aborted) return;
      if ($workspacesStore.loadError) {
        errored = true;
        return;
      }
      if (!$workspacesStore.personalWorkspace) await workspacesStore.loadPersonalWorkspace?.();
      const workspaces = [
        ...($workspacesStore.personalWorkspace ? [$workspacesStore.personalWorkspace] : []),
        ...$workspacesStore.regularWorkspaces,
      ];
      const { signal } = ac;
      const loaded = await fetchWorkspacePageSections(workspaces, { signal });
      if (signal.aborted) return;
      sections = loaded;
      for await (const batch of workspacesStore.remainingRegularPages({ signal })) {
        const next = await fetchWorkspacePageSections(batch, { signal });
        if (signal.aborted) return;
        sections.push(...next);
      }
    } catch (err) {
      if (seq === loadSeq && !ac.signal.aborted) {
        console.error('Failed to load pages:', err);
        errored = true;
      }
    } finally {
      if (seq === loadSeq) {
        loading = false;
        loadController = null;
      }
    }
  }

  onMount(load);
  onDestroy(() => loadController?.abort());
</script>

<MobileSearchHeader
  title={t('pages.treeHeading')}
  bind:filter
  filterTestId="mobile-pages-filter"
  placeholder={t('mobile.pages.filter')}
/>

<div class="mobile-grouped-list pages-list" data-testid="mobile-pages-view">
  <MobileListState
    loading={loading}
    errored={errored}
    rowCount={visibleSections.reduce((n, s) => n + s.pages.length, 0)}
    errorMessage={t('pages.errorLoadTree')}
    emptyMessage={trimmedFilter ? t('mobile.pages.noMatches') : t('pages.treeEmptyTitle')}
    onretry={load}
  >
    {#each visibleSections as section (section.workspace.id)}
      <h2 class="ws-name" data-testid={`mobile-pages-section-${section.workspace.id}`}>
        {section.workspace.name}
      </h2>
      <div class="rows">
        {#each section.pages as page (page.id)}
          <button
            class="row"
            style:padding-left={`calc(0.875rem + ${Math.min(page.depth ?? 0, 6) * 0.75}rem)`}
            onclick={() => openPage(section.workspace.id, page.id)}
            data-testid={`mobile-page-row-${page.id}`}
            data-page-id={page.id}
            type="button"
          >
            <span class="row-main">
              <span class="row-title">
                {#if page.is_home}<House size={13} class="home-icon" />{/if}
                {page.title}
              </span>
              {#if page.excerpt}
                <span class="row-excerpt">{page.excerpt}</span>
              {/if}
            </span>
            <span class="row-side">
              {#if page.updated_at}
                <time class="row-time">{formatRelativeCompact(new Date(page.updated_at))}</time>
              {/if}
              <ChevronRight size={16} class="chev" />
            </span>
          </button>
        {/each}
      </div>
    {/each}
  </MobileListState>
</div>

<style>
  .pages-list { padding: 0.25rem 0 1rem; }
</style>
