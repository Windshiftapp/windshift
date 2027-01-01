<script>
  import { t } from '../../stores/i18n.svelte.js';
  import { portalBoards } from '../../api/portalBoards.js';
  import Button from '../../components/Button.svelte';
  import Pagination from '../../components/Pagination.svelte';
  import StateDisplay from '../../components/StateDisplay.svelte';
  import TextField from '../../components/TextField.svelte';

  /**
   * @type {{
   *   channelId: number,
   *   onselect: (candidate: { collection_id: number, name: string, workspace_name: string, owner_name: string }) => void,
   *   oncancel: () => void,
   * }}
   */
  let { channelId, onselect, oncancel } = $props();

  const pageSize = 10;
  let query = $state('');
  let page = $state(1);
  let result = $state(null);
  let loading = $state(true);
  let error = $state('');
  let requestSequence = 0;

  const items = $derived(result?.data ?? []);
  const total = $derived(result?.pagination?.total_items ?? 0);
  const instanceEnabled = $derived(result?.meta?.instance_enabled !== false);

  async function load(search, currentPage) {
    const sequence = ++requestSequence;
    loading = true;
    error = '';
    try {
      const response = await portalBoards.candidates(channelId, {
        q: search,
        page: currentPage,
        pageSize,
      });
      if (sequence !== requestSequence) return;
      result = response;
    } catch (err) {
      if (sequence !== requestSequence) return;
      result = null;
      error = err.message || 'Could not load boards.';
    } finally {
      if (sequence === requestSequence) loading = false;
    }
  }

  $effect(() => {
    const term = query;
    const currentPage = page;
    const timer = setTimeout(() => void load(term, currentPage), 200);
    return () => clearTimeout(timer);
  });

  function resetResults() {
    requestSequence++;
    result = null;
    loading = true;
    error = '';
  }

  function search(value) {
    if (value === query) return;
    query = value;
    page = 1;
    resetResults();
  }

  function changePage(event) {
    if (event.detail.page === page) return;
    page = event.detail.page;
    resetResults();
  }
</script>

<section class="space-y-3 rounded border border-ds-border p-4" data-testid="portal-board-picker">
  <div>
    <h5>{t('migratedCopy.portalBoardPicker.addBoard')}</h5>
    <p class="text-sm text-ds-text-subtle">
      Only boards you can already share are listed. Adding one here does not change its
      standalone sharing or audience.
    </p>
  </div>
  <TextField
    id="portal-board-search"
    dataTestid="portal-board-search"
    label="Search boards"
    value={query}
    oninput={(event) => search(event.currentTarget.value)}
  />
  {#if error}
    <StateDisplay
      type="error"
      title={t('migratedCopy.portalBoardPicker.couldNotLoadBoards')}
      message={error}
      onRetry={() => load(query, page)}
      dataTestid="portal-board-candidates-error"
    />
  {:else if loading && !result}
    <StateDisplay type="loading" message="Loading boards..." />
  {:else if !instanceEnabled}
    <StateDisplay
      type="empty"
      title={t('migratedCopy.portalBoardPicker.boardSharingIsPaused')}
      description="An administrator must enable public board sharing on this instance before boards can be added to a portal."
      dataTestid="portal-board-candidates-paused"
    />
  {:else if items.length === 0}
    <StateDisplay
      type="empty"
      title={query.trim() ? 'No matching boards' : 'No eligible boards'}
      description={query.trim()
        ? 'Try a different board name.'
        : 'Publish a board you manage in its sharing settings, then add it here.'}
      dataTestid="portal-board-candidates-empty"
    />
  {:else}
    <ul class="space-y-2" aria-label={t('migratedCopy.portalBoardPicker.eligibleBoards')}>
      {#each items as candidate (candidate.collection_id)}
        <li>
          <Button
            fullWidth
            class="justify-start"
            dataTestid={`portal-board-candidate-${candidate.collection_id}`}
            onclick={() => onselect(candidate)}
          >
            <span class="flex flex-col items-start gap-0.5">
              <span>{candidate.name}</span>
              <span class="text-sm text-ds-text-subtle">
                {candidate.workspace_name || 'Global'} · {candidate.owner_name || 'Unknown owner'}
              </span>
            </span>
          </Button>
        </li>
      {/each}
    </ul>
    <Pagination
      currentPage={page}
      totalItems={total}
      itemsPerPage={pageSize}
      showPageSizes={false}
      onpageChange={changePage}
    />
  {/if}
  <div class="flex justify-end">
    <Button dataTestid="portal-board-picker-cancel" onclick={oncancel}>{t('common.cancel')}</Button>
  </div>
</section>
