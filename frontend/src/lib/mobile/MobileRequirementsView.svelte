<script>
  import ChevronRight from '@lucide/svelte/icons/chevron-right';
  import { navigate } from '../router.js';
  import { workspacePermissions } from '../stores/workspacePermissions.svelte.js';
  import { t } from '../stores/i18n.svelte.js';
  import { canCreateRequirementInAnyWorkspace } from '../features/requirements/requirementFormHelpers.js';
  import { formatRelativeCompact } from '../utils/dateFormatter.js';
  import Lozenge from '../components/Lozenge.svelte';
  import { requirementStatusLozenge } from '../features/requirements/requirementStatuses.js';
  import { requirements } from '../api/requirements.js';
  import { requirementTypeLabel } from '../features/requirements/requirementTypes.js';
  import MobileListState from './MobileListState.svelte';
  import MobileSearchHeader from './MobileSearchHeader.svelte';
  import {
    fetchWorkspaceRequirementSections,
    requirementMatchesQuery,
  } from './mobileRequirementsData.js';
  import './mobileGroupedList.css';

  let sections = $state([]);
  let loading = $state(true);
  let errored = $state(false);
  let filter = $state('');
  let loadSeq = 0;

  let { workspaces } = $props();
  const canCreate = $derived(
    canCreateRequirementInAnyWorkspace(workspacePermissions, workspaces)
  );
  const trimmedFilter = $derived(filter.trim().toLowerCase());

  const visibleSections = $derived(
    !trimmedFilter
      ? sections
      : sections
          .map((s) => ({
            ...s,
            requirements: s.requirements.filter((req) => requirementMatchesQuery(req, trimmedFilter)),
          }))
          .filter((s) => s.requirements.length > 0)
  );

  function openRequirement(workspaceId, requirementNumber) {
    navigate(`/m/requirements/${workspaceId}/${requirementNumber}`);
  }

  function openCreate() {
    navigate('/m/requirements/new');
  }

  async function load() {
    const seq = ++loadSeq;
    loading = true;
    errored = false;
    try {
      const loaded = await fetchWorkspaceRequirementSections(workspaces);
      const catalogs = await Promise.allSettled(loaded.map(({ workspace }) => requirements.typeSettings(workspace.id)));
      if (seq !== loadSeq) return;
      sections = loaded.map((section, i) => ({
        ...section, types: catalogs[i].status === 'fulfilled' ? catalogs[i].value.types : [],
      }));
    } catch (err) {
      console.error('Failed to load requirements:', err);
      if (seq === loadSeq) errored = true;
    } finally {
      if (seq === loadSeq) loading = false;
    }
  }

  $effect(() => { void load(); });
</script>

<MobileSearchHeader
  title={t('requirements.navTitle')}
  bind:filter
  filterTestId="mobile-requirements-filter"
  placeholder={t('requirements.mobile.filterPlaceholder')}
  {canCreate}
  createLabel={t('requirements.create')}
  createTestId="mobile-requirements-create"
  oncreate={openCreate}
/>

<div class="mobile-grouped-list requirements-list" data-testid="mobile-requirements-view">
  <MobileListState
    loading={loading}
    errored={errored}
    rowCount={visibleSections.reduce((n, s) => n + s.requirements.length, 0)}
    errorMessage={t('requirements.mobile.loadError')}
    emptyMessage={trimmedFilter ? t('requirements.mobile.emptyFiltered') : t('requirements.emptyTitle')}
    onretry={load}
  >
    {#each visibleSections as section (section.workspace.id)}
      <div class="ws-block" data-testid={`mobile-requirements-section-${section.workspace.id}`}>
        <h2 class="ws-name">{section.workspace.name}</h2>
        {#if section.totalItems > section.requirements.length}
          <p class="ws-hint">{t('requirements.mobile.truncatedList', { count: section.totalItems })}</p>
        {/if}
        <div class="rows">
          {#each section.requirements as req (`${section.workspace.id}-${req.requirement_number}`)}
            <button
              class="row row--tall"
              onclick={() => openRequirement(section.workspace.id, req.requirement_number)}
              data-testid="mobile-requirement-row"
              data-requirement-number={req.requirement_number}
              type="button"
            >
              <span class="row-main">
                <span class="row-key">
                  <Lozenge color="blue">{req.key}</Lozenge>
                </span>
                <span class="row-title">{req.page_title}</span>
                <span class="row-meta">
                  <Lozenge color="grey">{requirementTypeLabel(t, req.requirement_type, section.types)}</Lozenge>
                  <Lozenge color={requirementStatusLozenge(req.status)}>
                    {t(`requirements.status.${req.status}`)}
                  </Lozenge>
                </span>
              </span>
              <span class="row-side">
                {#if req.updated_at}
                  <time class="row-time">{formatRelativeCompact(new Date(req.updated_at))}</time>
                {/if}
                <ChevronRight size={16} class="chev" />
              </span>
            </button>
          {/each}
        </div>
      </div>
    {/each}
  </MobileListState>
</div>

<style>
  .requirements-list { padding: 0.25rem 0 1rem; }
</style>
