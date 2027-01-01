<script>
  let tabPanelElement = $state(null);
  import { untrack } from 'svelte';
  import { configurationSets } from '../api/configuration.js';
  import { workflows } from '../api/workflows.js';
  import StateDisplay from '../components/StateDisplay.svelte';
  import Button from '../components/Button.svelte';
  import BasePicker from '../pickers/BasePicker.svelte';
  import Modal from '../dialogs/Modal.svelte';
  import AlertBox from '../components/AlertBox.svelte';
  import MigrationMappingCard from '../features/migration/MigrationMappingCard.svelte';
  import Badge from '../components/Badge.svelte';
  import TabStrip from '../components/TabStrip.svelte';
  import X from '@lucide/svelte/icons/x';
  import Type from '@lucide/svelte/icons/type';
  import FileText from '@lucide/svelte/icons/file-text';
  import Flag from '@lucide/svelte/icons/flag';
  import Activity from '@lucide/svelte/icons/activity';
  import DialogFooter from '../dialogs/DialogFooter.svelte';
  import { t } from '../stores/i18n.svelte.js';
  import { objectDisplayName } from '../utils/systemLabels.js';
  import { invalidateWorkspaceConfiguration } from '../stores/referenceDataInvalidation.js';

  let {
    configurationSet = null,
    targetConfigurationSet = null,
    isVisible = $bindable(false),
    workspaceId = null,
    comprehensive = false,
    // Optional: pre-supplied analysis from a server 409 response. When set,
    // the assistant uses this directly instead of calling the analyze endpoint
    // (which would read stale DB state for intra-set workflow changes).
    preloadedAnalysis = null,
    // Optional: when set, the migration request will include
    // apply_workflow_to_config_set, instructing the server to update the
    // target configuration set's workflow_id atomically with the migration.
    applyWorkflowId = null,
    // Optional proposed item-type configs for an intra-set removal. The server
    // applies them atomically with the item remaps.
    applyItemTypeConfigs = null,
    onclose = null
  } = $props();

  let migrationAnalysis = $state(null);
  let isAnalyzing = $state(false);
  let isMigrating = $state(false);
  let analysisError = $state(null);
  let migrationError = $state(null);
  let migrationSuccess = $state(false);

  // Mappings for each dimension
  let statusMappings = $state([]);
  let itemTypeMappings = $state([]);
  const fieldVisibility = $derived((migrationAnalysis?.custom_field_migrations || [])
    .filter(field => field.action === 'keep' || field.action === 'orphan'));
  let priorityMappings = $state([]);

  // Tab state
  let activeTab = $state('status');

  $effect(() => {
    if (!isVisible) return;
    if (preloadedAnalysis) {
      // Hydration initializes editable state; user edits must not retrigger it.
      untrack(() => hydrateFromAnalysis(preloadedAnalysis));
    } else if (configurationSet || targetConfigurationSet) {
      analyzeMigration();
    }
  });

  function hydrateFromAnalysis(analysis) {
    isAnalyzing = false;
    analysisError = null;
    migrationAnalysis = analysis;
    activeTab = 'status';

    statusMappings = (analysis.status_migrations || []).map(migration => ({
      from_status: migration.current_status,
      from_status_id: migration.current_status_id,
      item_type_id: migration.item_type_id || null,
      item_type_name: migration.item_type_name || null,
      to_status_id: migration.suggested_status_id || null,
      item_count: migration.item_count,
      requires_migration: migration.requires_migration
    }));
    itemTypeMappings = (analysis.item_type_migrations || []).map(migration => ({
      from_item_type_id: migration.current_item_type_id,
      from_item_type_name: migration.current_item_type_name,
      to_item_type_id: migration.suggested_item_type_id || null,
      to_item_type_name: migration.suggested_item_type_name || '',
      item_count: migration.item_count,
      requires_migration: migration.requires_migration,
      available_targets: Array.isArray(migration.available_targets)
        ? migration.available_targets
        : analysis.available_item_types || []
    }));
    priorityMappings = (analysis.priority_migrations || []).map(migration => ({
      from_priority_id: migration.current_priority_id,
      from_priority_name: migration.current_priority_name,
      to_priority_id: migration.suggested_priority_id || null,
      to_priority_name: migration.suggested_priority_name || '',
      item_count: migration.item_count,
      requires_migration: migration.requires_migration,
      available_targets: analysis.available_priorities || []
    }));

    if (itemTypeMappings.some(mapping => mapping.requires_migration)) activeTab = 'itemType';
    else if (priorityMappings.some(mapping => mapping.requires_migration)) activeTab = 'priority';
  }

  // Compute tab counts
  let statusCount = $derived(statusMappings.filter(m => m.requires_migration).length);
  let itemTypeCount = $derived(itemTypeMappings.filter(m => m.requires_migration).length);
  let priorityCount = $derived(priorityMappings.filter(m => m.requires_migration).length);

  async function analyzeMigration() {
    if (!workspaceId) return;
    if (!comprehensive && !configurationSet) return;
    if (comprehensive && !targetConfigurationSet) return;

    isAnalyzing = true;
    analysisError = null;
    migrationAnalysis = null;
    activeTab = 'status';

    try {
      let response;
      if (comprehensive) {
        response = await configurationSets.analyzeComprehensiveMigration(
          targetConfigurationSet.id,
          workspaceId
        );
      } else {
        response = await configurationSets.analyzeMigration(configurationSet.id, workspaceId);
      }
      hydrateFromAnalysis(response);
    } catch (error) {
      console.error('Migration analysis failed:', error);
      analysisError = error.message || 'Failed to analyze migration requirements';
    } finally {
      isAnalyzing = false;
    }
  }

  async function executeMigration() {
    if (!migrationAnalysis) return;

    // Validate status mappings
    const invalidStatusMappings = statusMappings.filter(mapping =>
      mapping.requires_migration && !mapping.to_status_id
    );
    if (invalidStatusMappings.length > 0) {
      migrationError = 'Please select target statuses for all items that require migration.';
      activeTab = 'status';
      return;
    }

    if (comprehensive) {
      // Validate item type mappings
      const invalidItemTypeMappings = itemTypeMappings.filter(mapping =>
        mapping.requires_migration && !mapping.to_item_type_id
      );
      if (invalidItemTypeMappings.length > 0) {
        migrationError = 'Please select target item types for all items that require migration.';
        activeTab = 'itemType';
        return;
      }

      // Validate priority mappings
      const invalidPriorityMappings = priorityMappings.filter(mapping =>
        mapping.requires_migration && !mapping.to_priority_id
      );
      if (invalidPriorityMappings.length > 0) {
        migrationError = 'Please select target priorities for all items that require migration.';
        activeTab = 'priority';
        return;
      }
    }

    isMigrating = true;
    migrationError = null;
    migrationSuccess = false;

    try {
      if (comprehensive) {
        const migrationRequest = {
          old_configuration_set_id: migrationAnalysis.old_config_set_id,
          new_configuration_set_id: migrationAnalysis.new_config_set_id,
          workspace_ids: migrationAnalysis.affected_workspaces,
          // Server performs the workspace_configuration_sets swap inside the
          // same transaction as the data migration — closes the TOCTOU window
          // where items created concurrently could end up orphaned. For the
          // intra-set workflow-change flow there is no swap to make (source
          // and target are the same config set), so suppress this flag.
          attach_after_migration: !applyWorkflowId && applyItemTypeConfigs == null,
          // For intra-set workflow change: atomically write the new workflow_id
          // to the target configuration set inside the migration transaction.
          ...(applyWorkflowId ? { apply_workflow_to_config_set: applyWorkflowId } : {}),
          ...(applyItemTypeConfigs != null
            ? { apply_item_type_configs_to_config_set: applyItemTypeConfigs }
            : {}),
          status_mappings: statusMappings
            .filter(mapping => mapping.to_status_id)
            .map(mapping => ({
              from_status: mapping.from_status,
              from_status_id: mapping.from_status_id,
              to_status_id: mapping.to_status_id,
              item_type_id: mapping.item_type_id,
              item_count: mapping.item_count
            })),
          item_type_mappings: itemTypeMappings
            .filter(mapping => mapping.requires_migration && mapping.to_item_type_id)
            .map(mapping => ({
              from_item_type_id: mapping.from_item_type_id,
              to_item_type_id: mapping.to_item_type_id
            })),
          priority_mappings: priorityMappings
            .filter(mapping => mapping.requires_migration && mapping.to_priority_id)
            .map(mapping => ({
              from_priority_id: mapping.from_priority_id,
              to_priority_id: mapping.to_priority_id
            }))
        };

        await configurationSets.executeComprehensiveMigration(migrationRequest);
      } else {
        const migrationRequest = {
          configuration_set_id: configurationSet.id,
          workspace_ids: migrationAnalysis.affected_workspaces,
          status_mappings: statusMappings
            .filter(mapping => mapping.to_status_id)
            .map(mapping => ({
              from_status: mapping.from_status,
              from_status_id: mapping.from_status_id,
              to_status_id: mapping.to_status_id,
              item_type_id: mapping.item_type_id,
              item_count: mapping.item_count
            }))
        };

        await configurationSets.executeMigration(migrationRequest);
      }

      migrationSuccess = true;

      // The migration reassigned the affected workspaces inside its own
      // transaction. Its plural endpoint only clears screen configs, so drop
      // each workspace's catalogs, status options, and priorities explicitly.
      for (const affectedWorkspaceId of migrationAnalysis?.affected_workspaces ?? []) {
        invalidateWorkspaceConfiguration(affectedWorkspaceId);
      }

      // Close the assistant after a brief delay
      setTimeout(() => {
        closeAssistant();
      }, 2000);

    } catch (error) {
      console.error('Migration execution failed:', error);
      migrationError = error.message || 'Failed to execute migration';
    } finally {
      isMigrating = false;
    }
  }

  function updateStatusMapping(fromStatus, itemTypeId, toStatusId) {
    statusMappings = statusMappings.map(mapping =>
      mapping.from_status === fromStatus && mapping.item_type_id === itemTypeId
        ? { ...mapping, to_status_id: toStatusId }
        : mapping
    );
  }

  function updateItemTypeMapping(fromItemTypeId, toItemTypeId, toItemTypeName) {
    itemTypeMappings = itemTypeMappings.map(mapping =>
      mapping.from_item_type_id === fromItemTypeId
        ? { ...mapping, to_item_type_id: toItemTypeId, to_item_type_name: toItemTypeName }
        : mapping
    );
  }

  function updatePriorityMapping(fromPriorityId, toPriorityId, toPriorityName) {
    priorityMappings = priorityMappings.map(mapping =>
      mapping.from_priority_id === fromPriorityId
        ? { ...mapping, to_priority_id: toPriorityId, to_priority_name: toPriorityName }
        : mapping
    );
  }

  function closeAssistant(cancelled = false) {
    const wasSuccessful = migrationSuccess;

    // Clean up state
    isVisible = false;
    migrationAnalysis = null;
    statusMappings = [];
    itemTypeMappings = [];
    priorityMappings = [];
    analysisError = null;
    migrationError = null;
    migrationSuccess = false;
    activeTab = 'status';

    // Call close callback with success/cancelled information
    onclose?.({
      success: wasSuccessful && !cancelled,
      cancelled: cancelled
    });
  }

  // Get available workflow statuses for dropdowns
  let workflowStatuses = $state([]);
  $effect(() => {
    if (migrationAnalysis && migrationAnalysis.new_workflow_id) {
      loadWorkflowStatuses();
    }
  });

  async function loadWorkflowStatuses() {
    try {
      const workflow = await workflows.get(migrationAnalysis.new_workflow_id);
      // Extract unique statuses from workflow transitions
      const statusSet = new Set();
      workflow.transitions.forEach(transition => {
        if (transition.from_status_id && transition.from_status_name) {
          statusSet.add(JSON.stringify({
            id: transition.from_status_id,
            name: transition.from_status_name
          }));
        }
        if (transition.to_status_id && transition.to_status_name) {
          statusSet.add(JSON.stringify({
            id: transition.to_status_id,
            name: transition.to_status_name
          }));
        }
      });

      workflowStatuses = Array.from(statusSet).map(status => JSON.parse(status))
        .sort((a, b) => a.name.localeCompare(b.name));
    } catch (error) {
      console.error('Failed to load workflow statuses:', error);
    }
  }

  // Check if migration is needed
  let requiresMigration = $derived(migrationAnalysis?.requires_migration ?? false);
  let hasUnmappableItemTypes = $derived(itemTypeMappings.some(mapping =>
    mapping.requires_migration && mapping.available_targets.length === 0
  ));
</script>

<Modal
  isOpen={isVisible}
  maxWidth="max-w-4xl"
  onclose={() => closeAssistant(true)}
>
  <div data-testid="migration-assistant" class="max-h-[90vh] overflow-hidden flex flex-col">
    <div class="px-6 py-4 border-b" style="border-color: var(--ds-border);">
      <div class="flex items-center justify-between">
        <h2 class="text-xl font-medium" style="color: var(--ds-text);">
          {comprehensive ? t('migrationAssistant.configSetMigration') : t('migrationAssistant.workflowMigration')}
        </h2>
        <Button
          variant="ghost"
          icon={X}
          onclick={() => closeAssistant(true)}
          title={t('common.close')}
        />
      </div>
      {#if comprehensive && migrationAnalysis}
        <p class="text-sm mt-1" style="color: var(--ds-text-subtle);">
          {t('migrationAssistant.migratingFrom')} <span>{migrationAnalysis.old_config_set_name}</span>
          {t('migrationAssistant.to')} <span>{migrationAnalysis.new_config_set_name}</span>
        </p>
      {:else if configurationSet}
        <p class="text-sm mt-1" style="color: var(--ds-text-subtle);">
          {t('migrationAssistant.configurationSet')}: <span>{configurationSet.name}</span>
        </p>
      {/if}
    </div>

    <div class="migration-assistant-content p-6 overflow-y-auto flex-1 min-h-0">
      {#if migrationError}
        <div class="mb-6">
          <AlertBox variant="error" message={migrationError} />
        </div>
      {/if}

      {#if isAnalyzing}
        <StateDisplay type="loading" message={t('migrationAssistant.analyzingMigration')} />
      {:else if analysisError}
        <AlertBox variant="error" message="{t('migrationAssistant.analysisFailed')}: {analysisError}" />
      {:else if migrationAnalysis}
        {#if !requiresMigration}
          <AlertBox variant="success" message="No Migration Required - All items ({migrationAnalysis.total_affected_items}) are compatible with the new configuration." />
        {:else}
          <div class="space-y-6">
            <AlertBox variant="warning" message="Migration Required - {migrationAnalysis.total_affected_items} items need migration. Please review the mappings below." />

            {#if comprehensive}
              <!-- Tabs for each dimension -->
              <TabStrip
                panelElement={tabPanelElement}
                tabs={[
                  { id: 'itemType', label: t('migrationAssistant.itemTypes'), count: itemTypeCount, countVariant: 'warning', icon: Type, testid: 'migration-tab-item-types' },
                  { id: 'fields', label: t('migrationAssistant.fields'), icon: FileText, testid: 'migration-tab-fields' },
                  { id: 'status', label: t('migrationAssistant.status'), count: statusCount, countVariant: 'warning', icon: Activity, testid: 'migration-tab-status' },
                  { id: 'priority', label: t('migrationAssistant.priority'), count: priorityCount, countVariant: 'warning', icon: Flag, testid: 'migration-tab-priority' }
                ]}
                bind:activeTab
              />
            {/if}

            <!-- Item Type Migrations -->
            <div bind:this={tabPanelElement}>
            {#if activeTab === 'itemType' && comprehensive}
              <div>
                <h3 class="text-lg font-medium mb-4" style="color: var(--ds-text);">{t('migrationAssistant.itemTypeMigrations')}</h3>
                {#if itemTypeMappings.length === 0}
                  <p class="text-sm" style="color: var(--ds-text-subtle);">{t('migrationAssistant.noItemsToMigrate')}</p>
                {:else}
                  <div class="space-y-4">
                    {#each itemTypeMappings as mapping}
                      <MigrationMappingCard
                        sourceLabel={objectDisplayName({ id: mapping.from_item_type_id, name: mapping.from_item_type_name }, 'item_type')}
                        itemCount={mapping.item_count}
                        requiresMigration={mapping.requires_migration}
                        dataTestId={`migration-item-type-${mapping.from_item_type_id ?? 'none'}`}
                      >
                        {#if mapping.requires_migration}
                          {#if mapping.available_targets.length === 0}
                            <div
                              data-testid={`migration-item-type-no-target-${mapping.from_item_type_id ?? 'none'}`}
                              class="text-sm"
                              style="color: var(--ds-text-danger);"
                            >
                              {t('migratedCopy.migrationAssistant.noItemTypeIsAvailableAtTheSameHierarchyLevel')}
                            </div>
                          {:else}
                            <div class="w-48">
                              <BasePicker
                                id={`migration-item-type-target-${mapping.from_item_type_id ?? 'none'}`}
                                bind:value={mapping.to_item_type_id}
                                items={mapping.available_targets}
                                placeholder={t('migrationAssistant.selectTargetType')}
                                showUnassigned={true}
                                unassignedLabel={t('migrationAssistant.selectTargetType')}
                                getValue={(type) => type.id}
                                getLabel={(type) => objectDisplayName(type, 'item_type')}
                                optionTestid={(option) => `migration-item-type-option-${mapping.from_item_type_id ?? 'none'}-${option.value ?? 'none'}`}
                                onSelect={(type) => {
                                  if (type) {
                                    updateItemTypeMapping(mapping.from_item_type_id, type.id, type.name);
                                  }
                                }}
                              />
                            </div>
                          {/if}
                        {:else}
                          <Badge variant="success" size="sm">
                            {objectDisplayName({ id: mapping.to_item_type_id, name: mapping.to_item_type_name }, 'item_type') || t('migrationAssistant.compatible')}
                          </Badge>
                        {/if}
                      </MigrationMappingCard>
                    {/each}
                  </div>
                {/if}
              </div>
            {/if}

            <!-- Custom Field Migrations -->
            {#if activeTab === 'fields' && comprehensive}
              <div>
                <h3 class="text-lg font-medium mb-4" style="color: var(--ds-text);">{t('migrationAssistant.customFieldChanges')}</h3>
                {#if fieldVisibility.length === 0}
                  <p class="text-sm" style="color: var(--ds-text-subtle);">{t('migrationAssistant.noFieldChanges')}</p>
                {:else}
                  <div class="space-y-4">
                    {#each fieldVisibility as mapping}
                      <div class="rounded p-4" style="background-color: var(--ds-surface-raised);">
                        <div class="flex items-center justify-between">
                          <div class="flex-1">
                            <div class="flex items-center space-x-3">
                              <span style="color: var(--ds-text);">{mapping.field_name}</span>
                              <span class="text-xs px-2 py-0.5 rounded" style="background-color: var(--ds-background-neutral); color: var(--ds-text-subtle);">
                                {mapping.field_type}
                              </span>
                            </div>
                            <div class="mt-2">
                              {#if mapping.action === 'keep'}
                                <Badge variant="success" size="sm">
                                  Kept - {mapping.item_count} values
                                </Badge>
                              {:else if mapping.action === 'orphan'}
                                <Badge variant="info" size="sm">
                                  Hidden (data preserved) - {mapping.item_count} values
                                </Badge>
                              {/if}
                            </div>
                          </div>
                        </div>
                      </div>
                    {/each}
                  </div>
                {/if}
              </div>
            {/if}

            <!-- Status Migrations -->
            {#if activeTab === 'status' || !comprehensive}
              <div>
                <h3 class="text-lg font-medium mb-4" style="color: var(--ds-text);">{t('migrationAssistant.statusMigrations')}</h3>
                {#if statusMappings.length === 0}
                  <p class="text-sm" style="color: var(--ds-text-subtle);">{t('migrationAssistant.noStatusChanges')}</p>
                {:else}
                  <div class="space-y-4">
                    {#each statusMappings as mapping}
                      {@const note = mapping.item_type_name
                        ? objectDisplayName({ id: mapping.item_type_id, name: mapping.item_type_name }, 'item_type')
                        : ''}
                      <MigrationMappingCard
                        sourceLabel={mapping.from_status}
                        itemCount={mapping.item_count}
                        requiresMigration={mapping.requires_migration}
                        {note}
                      >
                        {#if mapping.requires_migration}
                          <div class="w-48">
                            <BasePicker
                              bind:value={mapping.to_status_id}
                              items={workflowStatuses}
                              placeholder={t('migrationAssistant.selectTargetStatus')}
                              showUnassigned={true}
                              unassignedLabel="Select target status..."
                              getValue={(status) => status.id}
                              getLabel={(status) => objectDisplayName(status, 'status')}
                              onSelect={(status) => {
                                if (status) {
                                  updateStatusMapping(mapping.from_status, mapping.item_type_id, status.id);
                                }
                              }}
                            />
                          </div>
                        {:else}
                          <Badge variant="success" size="sm">
                            {objectDisplayName(workflowStatuses.find(s => s.id === mapping.to_status_id), 'status') || t('migrationAssistant.compatible')}
                          </Badge>
                        {/if}
                      </MigrationMappingCard>
                    {/each}
                  </div>
                {/if}
              </div>
            {/if}

            <!-- Priority Migrations -->
            {#if activeTab === 'priority' && comprehensive}
              <div>
                <h3 class="text-lg font-medium mb-4" style="color: var(--ds-text);">{t('migrationAssistant.priorityMigrations')}</h3>
                {#if priorityMappings.length === 0}
                  <p class="text-sm" style="color: var(--ds-text-subtle);">{t('migrationAssistant.noItemsToMigrate')}</p>
                {:else}
                  <div class="space-y-4">
                    {#each priorityMappings as mapping}
                      <MigrationMappingCard
                        sourceLabel={objectDisplayName({ id: mapping.from_priority_id, name: mapping.from_priority_name }, 'priority')}
                        itemCount={mapping.item_count}
                        requiresMigration={mapping.requires_migration}
                      >
                        {#if mapping.requires_migration}
                          <div class="w-48">
                            <BasePicker
                              bind:value={mapping.to_priority_id}
                              items={mapping.available_targets}
                              placeholder={t('migrationAssistant.selectTargetPriority')}
                              showUnassigned={true}
                              unassignedLabel="Select target priority..."
                              getValue={(priority) => priority.id}
                              getLabel={(priority) => objectDisplayName(priority, 'priority')}
                              onSelect={(priority) => {
                                if (priority) {
                                  updatePriorityMapping(mapping.from_priority_id, priority.id, priority.name);
                                }
                              }}
                            />
                          </div>
                        {:else}
                          <Badge variant="success" size="sm">
                            {objectDisplayName({ id: mapping.to_priority_id, name: mapping.to_priority_name }, 'priority') || t('migrationAssistant.compatible')}
                          </Badge>
                        {/if}
                      </MigrationMappingCard>
                    {/each}
                  </div>
                {/if}
              </div>
            {/if}

            </div>
            {#if migrationSuccess}
              <AlertBox variant="success" message="Migration Completed - All items have been successfully migrated." />
            {/if}
          </div>
        {/if}
      {/if}
    </div>

    {#if migrationAnalysis && requiresMigration && !migrationSuccess}
      <DialogFooter
        class="flex-shrink-0"
        onCancel={() => closeAssistant(true)}
        onConfirm={executeMigration}
        confirmLabel={t('migrationAssistant.executeMigration')}
        confirmDisabled={hasUnmappableItemTypes}
        loading={isMigrating}
        loadingLabel={t('migrationAssistant.migrating')}
      />
    {/if}
  </div>
</Modal>
