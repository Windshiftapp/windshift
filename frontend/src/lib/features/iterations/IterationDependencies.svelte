<script>
  import { t } from '../../stores/i18n.svelte.js';
  import { onMount, untrack } from 'svelte';
  import { ai, llmProviders } from '../../api/ai.js';
  import { iterations } from '../../api/planning.js';
  import IconMessageChatbot from '@tabler/icons-svelte-runes/icons/message-chatbot';
  import IconRotate from '@tabler/icons-svelte-runes/icons/rotate';
  import IconCircleCheck from '@tabler/icons-svelte-runes/icons/circle-check';
  import IconAlertCircle from '@tabler/icons-svelte-runes/icons/alert-circle';
  import IconSquareCheck from '@tabler/icons-svelte-runes/icons/square-check';
  import IconSquare from '@tabler/icons-svelte-runes/icons/square';
  import IconArrowRight from '@tabler/icons-svelte-runes/icons/arrow-right';
  import IconCalendar from '@tabler/icons-svelte-runes/icons/calendar';
  import IconWorld from '@tabler/icons-svelte-runes/icons/world';
  import IconBuilding from '@tabler/icons-svelte-runes/icons/building';
  import { navigate } from '../../router.js';
  import PageHeader from '../../layout/PageHeader.svelte';
  import Card from '../../components/Card.svelte';
  import Spinner from '../../components/Spinner.svelte';
  import Button from '../../components/Button.svelte';
  import BackButton from '../../components/BackButton.svelte';
  import Select from '../../components/Select.svelte';
  import Lozenge from '../../components/Lozenge.svelte';
  import ItemKey from '../../components/ItemKey.svelte';
  import { successToast, errorToast } from '../../stores/toasts.svelte.js';
  import { workspacePermissions } from '../../stores/workspacePermissions.svelte.js';
  import ItemPicker from '../../pickers/ItemPicker.svelte';
  import DescriptionText from '../../components/DescriptionText.svelte';
  import { buildIterationPickerConfig } from './iterationPickerUtils.js';

  let { iterationId } = $props();

  let loading = $state(false);
  let accepting = $state(false);
  let result = $state(null);
  let error = $state('');
  let accepted = $state(false);
  let acceptResult = $state(null);
  let connections = $state([]);
  let selectedConnectionId = $state(null);
  let selected = $state(new Set());
  let iteration = $state(null);
  let allIterations = $state([]);
  let compareIterationIds = $state([]);

  onMount(async () => {
    try {
      const [conns, iter, iters] = await Promise.all([
        llmProviders.getEnabled(),
        iterations.get(iterationId),
        iterations.getAll()
      ]);
      connections = conns;
      iteration = iter;
      allIterations = iters;
      const def = conns.find(c => c.is_default);
      if (def) selectedConnectionId = def.id;
    } catch (e) {
      console.error('Failed to load initial data:', e);
    }
  });

  function canAcceptSuggestion(suggestion) {
    return (
      workspacePermissions.canEdit(suggestion.source_workspace_id) &&
      workspacePermissions.canView(suggestion.target_workspace_id)
    );
  }

  const acceptableIndexes = $derived(
    (result?.suggestions ?? [])
      .map((suggestion, index) => (canAcceptSuggestion(suggestion) ? index : -1))
      .filter((index) => index >= 0)
  );
  const acceptableIndexSet = $derived(new Set(acceptableIndexes));
  const selectedAcceptable = $derived(
    [...selected].filter((index) => acceptableIndexSet.has(index))
  );
  const hasAcceptableSuggestions = $derived(acceptableIndexes.length > 0);

  let autoSelectedResult = null;
  $effect(() => {
    const current = result;
    if (!current) {
      autoSelectedResult = null;
      return;
    }
    if (current === autoSelectedResult) return;
    autoSelectedResult = current;
    selected = new Set(acceptableIndexes);
  });

  $effect(() => {
    const allowed = acceptableIndexSet;
    untrack(() => {
      if ([...selected].some((index) => !allowed.has(index))) {
        selected = new Set([...selected].filter((index) => allowed.has(index)));
      }
    });
  });

  async function analyze() {
    loading = true;
    error = '';
    result = null;
    accepted = false;
    acceptResult = null;
    selected = new Set();

    try {
      result = await ai.analyzeDependencies(
        iterationId,
        compareIterationIds.length > 0 ? { compare_iteration_ids: compareIterationIds } : {},
        selectedConnectionId
      );
    } catch (err) {
      console.error('Dependency analysis failed:', err);
      error = err.message || 'Failed to analyze dependencies. Is the LLM service running?';
    } finally {
      loading = false;
    }
  }

  async function handleAccept() {
    if (selectedAcceptable.length === 0 || !hasAcceptableSuggestions) return;
    accepting = true;

    const payload = result.suggestions
      .filter((_, i) => selectedAcceptable.includes(i))
      .map(s => ({
        source_item_id: s.source_item_id,
        target_item_id: s.target_item_id,
        link_type_id: s.link_type_id,
      }));

    try {
      acceptResult = await ai.acceptDependencies(iterationId, payload);
      accepted = true;
      successToast(`Created ${acceptResult.created} dependency link${acceptResult.created !== 1 ? 's' : ''}`);
    } catch (err) {
      console.error('Failed to accept dependencies:', err);
      errorToast(err.message || 'Failed to create dependency links');
    } finally {
      accepting = false;
    }
  }

  function toggleItem(index) {
    if (!result?.suggestions?.[index] || !canAcceptSuggestion(result.suggestions[index])) return;
    const next = new Set(selected);
    if (next.has(index)) {
      next.delete(index);
    } else {
      next.add(index);
    }
    selected = next;
  }

  function toggleAll() {
    if (!result?.suggestions || !hasAcceptableSuggestions) return;
    const allSelected = selectedAcceptable.length === acceptableIndexes.length;
    selected = allSelected ? new Set() : new Set(acceptableIndexes);
  }

  function describeSkipped(response) {
    if (!response) return '';
    const parts = [];
    if (response.unavailable > 0) parts.push(`${response.unavailable} not permitted or unavailable`);
    if (response.duplicate > 0) parts.push(`${response.duplicate} already existed`);
    if (response.failed > 0) parts.push(`${response.failed} failed`);
    if (parts.length === 0 && response.skipped > 0) parts.push(`${response.skipped} skipped`);
    return parts.join(', ');
  }

  const relationshipColors = {
    depends_on: 'orange',
    blocks: 'red',
    relates_to: 'blue',
  };

  const relationshipLabels = {
    depends_on: 'Depends On',
    blocks: 'Blocks',
    relates_to: 'Relates To',
  };

  let allSelected = $derived(
    acceptableIndexes.length > 0 && selectedAcceptable.length === acceptableIndexes.length
  );

  // Iterations available for comparison (exclude current)
  let availableIterations = $derived(
    allIterations.filter(i => String(i.id) !== String(iterationId))
  );

  const iterationConfig = buildIterationPickerConfig({
    icon: {
      type: 'component',
      source: (item) => (item.is_global ? IconWorld : IconBuilding),
    },
    searchFields: ['name', 'description'],
    calendarIcon: IconCalendar,
  });
</script>

<div class="flex min-h-screen" style="background-color: var(--ds-surface);">
  <div class="flex-1 max-w-5xl mx-auto p-6">
  <PageHeader
    icon={IconMessageChatbot}
    title={t('settings.aiFeatures.features.dependency_analysis.name')}
    subtitle={iteration ? `Analyze dependencies for ${iteration.name}` : 'AI-powered dependency detection'}
  />

  <!-- Back link -->
  <BackButton
    href={`/iterations/${iterationId}`}
    label="Back to Iteration"
    class="mb-6"
  />

  <div class="space-y-6">
    {#if !result && !loading}
      <!-- Initial state -->
      <Card variant="raised" padding="default">
        <div class="flex flex-col items-center py-8 gap-4">
          <div class="rounded-full p-4" style="background-color: var(--ds-surface-sunken);">
            <IconMessageChatbot size={32} style="color: var(--ds-text-subtle);" />
          </div>
          <p class="text-sm text-center max-w-md" style="color: var(--ds-text-subtle);">
            {t('migratedCopy.iterationDependencies.analyzeItemsInThisIterationToDiscoverDependencyRelationshipsBetweenWor')}
          </p>
          {#if connections.length > 0}
            <div class="flex items-center gap-2">
              <label for="ai-model-select" class="text-xs" style="color: var(--ds-text-subtle);">{t('migratedCopy.iterationDependencies.aiModel')}</label>
              <Select
                id="ai-model-select"
                options={connections.map(conn => ({ value: conn.id, label: conn.name }))}
                bind:value={selectedConnectionId}
                size="small"
              />
            </div>
          {/if}
          {#if availableIterations.length > 0}
            <div class="w-full max-w-sm">
              <div class="text-xs block mb-1" style="color: var(--ds-text-subtle);">{t('migratedCopy.iterationDependencies.compareWithIterationsOptional')}</div>
              <ItemPicker
                multiSelect={true}
                bind:values={compareIterationIds}
                maxSelections={4}
                items={availableIterations}
                config={iterationConfig}
                placeholder={t('migratedCopy.iterationDependencies.selectIterationsToCompare')}
                allowClear={true}
              />
            </div>
          {/if}
          <Button variant="primary" onclick={analyze}>
            {t('migratedCopy.iterationDependencies.analyzeDependencies')}
          </Button>
        </div>
      </Card>

    {:else if loading}
      <!-- Loading state -->
      <Card variant="raised" padding="default">
        <div class="flex flex-col items-center py-8 gap-3">
          <Spinner size="md" />
          <p class="text-sm" style="color: var(--ds-text-subtle);">{t('migratedCopy.iterationDependencies.analyzingDependencies')}</p>
        </div>
      </Card>

    {:else if error}
      <!-- Error state -->
      <Card variant="outlined" padding="default">
        <div class="flex items-start gap-2">
          <IconAlertCircle size={16} style="color: var(--ds-text-danger); flex-shrink: 0; margin-top: 2px;" />
          <p class="text-sm" style="color: var(--ds-text-danger);">{error}</p>
        </div>
      </Card>
      <Button variant="secondary" onclick={analyze} icon={IconRotate}>
        {t('migratedCopy.iterationDependencies.tryAgain')}
      </Button>

    {:else if accepted}
      <!-- Success state -->
      <Card variant="raised" padding="default">
        <div class="flex flex-col items-center py-6 gap-3">
          <div class="rounded-full p-3" style="background-color: color-mix(in srgb, var(--ds-icon-success) 15%, transparent);">
            <IconCircleCheck size={28} style="color: var(--ds-icon-success);" />
          </div>
          <p class="text-sm" style="color: var(--ds-text);">
            Created {acceptResult?.created || 0} dependency link{acceptResult?.created !== 1 ? 's' : ''}
            {#if describeSkipped(acceptResult)}
              <span style="color: var(--ds-text-subtle);"> ({describeSkipped(acceptResult)})</span>
            {/if}
          </p>
          <div class="flex items-center gap-3">
            <Button variant="primary" href={`/iterations/${iterationId}`}>
              {t('migratedCopy.iterationDependencies.backToIteration')}
            </Button>
            <Button variant="secondary" onclick={analyze} icon={IconRotate}>
              {t('migratedCopy.iterationDependencies.analyzeAgain')}
            </Button>
          </div>
        </div>
      </Card>

    {:else if result}
      <!-- Results view -->

      <!-- Summary card -->
      <Card variant="raised" padding="default">
        <div class="text-sm space-y-1" style="color: var(--ds-text-subtle);">
          <p>
            <span style="color: var(--ds-text);">{result.items_analyzed}</span> items analyzed
            across <span style="color: var(--ds-text);">{result.workspaces_included?.length || 0}</span> workspace{result.workspaces_included?.length !== 1 ? 's' : ''}
          </p>
          {#if result.existing_links_filtered > 0}
            <p>{result.existing_links_filtered} existing link{result.existing_links_filtered !== 1 ? 's' : ''} filtered</p>
          {/if}
          {#if result.iterations_included?.length > 0}
            <p>Iterations: {result.iterations_included.join(', ')}</p>
          {/if}
        </div>
      </Card>

      {#if result.suggestions && result.suggestions.length > 0}
        <!-- Select all bar -->
        {#if hasAcceptableSuggestions}
          <div class="flex items-center gap-2 pb-2 border-b" style="border-color: var(--ds-border);">
            <button
              class="inline-flex items-center gap-2 text-xs transition-colors"
              style="color: var(--ds-text-subtle);"
              onclick={toggleAll}
            >
              {#if allSelected}
                <IconSquareCheck class="w-4 h-4" style="color: var(--ds-interactive);" />
              {:else}
                <IconSquare class="w-4 h-4" />
              {/if}
              {allSelected ? 'Deselect all' : 'Select all'}
            </button>
            <span class="text-xs" style="color: var(--ds-text-subtle);">
              ({selectedAcceptable.length} of {acceptableIndexes.length} selected)
            </span>
          </div>
        {/if}

        <!-- Suggestion cards -->
        <div class="space-y-2">
          {#each result.suggestions as suggestion, i}
            {@const acceptable = canAcceptSuggestion(suggestion)}
            <button
              class="w-full text-left p-4 rounded-lg border transition-colors disabled:cursor-not-allowed disabled:opacity-60"
              style="border-color: {selected.has(i) ? 'var(--ds-interactive)' : 'var(--ds-border)'}; background-color: {selected.has(i) ? 'var(--ds-surface-selected)' : 'var(--ds-surface-raised)'};"
              disabled={!acceptable}
              data-testid={`dependency-suggestion-${i}`}
              onclick={() => toggleItem(i)}
            >
              <div class="flex items-start gap-3">
                <!-- Checkbox -->
                <div class="flex-shrink-0 mt-0.5">
                  {#if selected.has(i)}
                    <IconSquareCheck class="w-4 h-4" style="color: var(--ds-interactive);" />
                  {:else}
                    <IconSquare class="w-4 h-4" style="color: var(--ds-text-subtle);" />
                  {/if}
                </div>

                <!-- Content -->
                <div class="flex-1 min-w-0 space-y-2">
                  <!-- Source item -->
                  <div class="flex items-center gap-2 flex-wrap">
                    <ItemKey itemKey={suggestion.source_item_key} variant="badge" />
                    <span class="text-sm truncate" style="color: var(--ds-text);">
                      {suggestion.source_item_title}
                    </span>
                  </div>

                  <!-- Arrow -->
                  <div class="flex items-center gap-2 pl-1">
                    <IconArrowRight class="w-3.5 h-3.5" style="color: var(--ds-text-subtlest);" />
                    <span class="text-xs" style="color: var(--ds-text-subtlest);">
                      {relationshipLabels[suggestion.relationship] || suggestion.relationship}
                    </span>
                  </div>

                  <!-- Target item -->
                  <div class="flex items-center gap-2 flex-wrap">
                    <ItemKey itemKey={suggestion.target_item_key} variant="badge" />
                    <span class="text-sm truncate" style="color: var(--ds-text);">
                      {suggestion.target_item_title}
                    </span>
                  </div>

                  <!-- Lozenges + Reason -->
                  <div class="flex items-center gap-2 flex-wrap mt-1">
                    <Lozenge
                      color={relationshipColors[suggestion.relationship] || 'blue'}
                      text={relationshipLabels[suggestion.relationship] || suggestion.relationship}
                    />
                    {#if suggestion.cross_iteration}
                      <Lozenge color="blue" text="Cross-Iteration" />
                    {/if}
                  </div>
                  {#if suggestion.reason}
                    <DescriptionText variant="subtlest">
                      {suggestion.reason}
                    </DescriptionText>
                  {/if}
                  {#if !acceptable}
                    <p class="text-xs text-ds-text-subtle">
                      {t('migratedCopy.iterationDependencies.youDoNotHavePermissionToCreateThisDependencyLink')}
                    </p>
                  {/if}
                </div>
              </div>
            </button>
          {/each}
        </div>

        <!-- Action bar -->
        <div class="flex items-center gap-3">
          {#if hasAcceptableSuggestions}
            <Button variant="primary" onclick={handleAccept} disabled={selectedAcceptable.length === 0} loading={accepting}>
              Accept Selected ({selectedAcceptable.length})
            </Button>
          {:else}
            <p class="text-sm text-ds-text-subtle" data-testid="dependency-accept-unavailable">
              {t('migratedCopy.iterationDependencies.youNeedEditPermissionOnTheSourceWorkspaceToAcceptDependencyLinks')}
            </p>
          {/if}
          <Button variant="secondary" onclick={analyze} icon={IconRotate}>
            {t('migratedCopy.iterationDependencies.reAnalyze')}
          </Button>
        </div>
      {:else}
        <!-- Empty state -->
        <Card variant="raised" padding="default">
          <div class="flex flex-col items-center py-6 gap-3">
            <p class="text-sm" style="color: var(--ds-text-subtle);">
              {t('migratedCopy.iterationDependencies.noDependenciesDetectedBetweenItemsInThisIteration')}
            </p>
            <div class="flex items-center gap-3">
              <Button variant="primary" href={`/iterations/${iterationId}`}>
                {t('migratedCopy.iterationDependencies.backToIteration')}
              </Button>
              <Button variant="secondary" onclick={analyze} icon={IconRotate}>
                {t('migratedCopy.iterationDependencies.reAnalyze')}
              </Button>
            </div>
          </div>
        </Card>
      {/if}
    {/if}
  </div>
  </div>
</div>
