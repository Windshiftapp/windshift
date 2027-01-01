<script>
  import { t } from '../stores/i18n.svelte.js';
  import { onMount } from 'svelte';
  import { currentRoute } from '../router.js';
  import { currentWorkspace, workspacesStore } from '../stores/workspaces.svelte.js';
  import { workspaceDataStore } from '../stores/workspaceDataStore.svelte.js';
  import CheckSquare from '@lucide/svelte/icons/square-check';
  import TodoList from '../features/items/TodoList.svelte';
  import PageHeader from '../layout/PageHeader.svelte';

  let { workspaceId } = $props();

  let workspace = $state(null);
  let loading = $state(true);

  // Derived workspace ID: use personal workspace from store if on personal route
  let effectiveWorkspaceId = $derived(
    $currentRoute.path?.startsWith('/personal')
      ? $workspacesStore.personalWorkspace?.id
      : workspaceId
  );

  onMount(async () => {
    // Wait for personal workspace to load if on personal route
    if ($currentRoute.path?.startsWith('/personal')) {
      await workspacesStore.loadPersonalWorkspace();
    }

    if (effectiveWorkspaceId) {
      await loadWorkspace();
    }
    loading = false;
  });

  async function loadWorkspace() {
    try {
      await workspaceDataStore.initialize(effectiveWorkspaceId);
      workspace = workspaceDataStore.workspace;
      currentWorkspace.hydrate(workspace);
    } catch (error) {
      console.error('Failed to load workspace:', error);
    }
  }
</script>

{#if loading}
  <div class="p-6">
    <div class="animate-pulse">{t('common.loading')}</div>
  </div>
{:else if workspace}
  {#if workspace.is_personal}
    <!-- Personal Todo Workspace - Simplified Interface -->
    <div class="p-6" style="background-color: var(--ds-surface); min-height: 100vh;">
      <PageHeader
        icon={CheckSquare}
        title={workspace.name}
        subtitle={t('migratedCopy.workspaceDetail.personalTaskManagement')}
      >
        {#snippet actions()}
          <span class="inline-flex items-center px-2 py-1 rounded text-xs bg-ds-accent-orange-subtle text-ds-text-accent-orange">
            {t('time.reports.personal')}
          </span>
        {/snippet}
      </PageHeader>

      <!-- Todo List Interface -->
      <TodoList workspaceId={effectiveWorkspaceId} />
    </div>
  {/if}
{:else}
  <div class="p-6">
    <div class="text-center" style="color: var(--ds-text-subtle);">
      {t('collections.workspaceNotFound')}
    </div>
  </div>
{/if}
