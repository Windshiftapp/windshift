<script>
  import { t } from '../../stores/i18n.svelte.js';
  import FormField from '../../components/FormField.svelte';
  import { onMount } from 'svelte';
  import Spinner from '../../components/Spinner.svelte';
  import StateDisplay from '../../components/StateDisplay.svelte';
  import { ai } from '../../api/ai.js';
  import { workspaceSCM } from '../../api/scm.js';
  import { milestones } from '../../api/planning.js';
  import { successToast, errorToast } from '../../stores/toasts.svelte.js';
  import Checkbox from '../../components/Checkbox.svelte';
  import Input from '../../components/Input.svelte';
  import Label from '../../components/Label.svelte';
  import Textarea from '../../components/Textarea.svelte';
  import DialogFooter from '../../dialogs/DialogFooter.svelte';
  import BasePicker from '../../pickers/BasePicker.svelte';
  import Tag from '@tabler/icons-svelte-runes/icons/tag';
  import IconMessageChatbot from '@tabler/icons-svelte-runes/icons/message-chatbot';
  import AlertBox from '../../components/AlertBox.svelte';
  import { createId } from '../../utils/uuid.js';
  import { loadMilestoneReleaseConnections } from './milestoneReleaseData.js';
	import TextField from '../../components/TextField.svelte';

  let { milestone, workspaceId = null, hasExistingRelease = false, onreleased, onclose } = $props();

  let loading = $state(true);
  let submitting = $state(false);
  let generatingNotes = $state(false);
  let generateError = $state(null);
  let aiAvailable = $state(false);

  // SCM connection list: raw objects from the API
  let connections = $state([]);
  let selectedConnectionId = $state(null);
  let repositories = $state([]);
  let selectedRepository = $state(''); // "owner/repo" full_name
  let loadingRepos = $state(false);
  let releaseMode = $state('create');
  let releaseCandidates = $state([]);
  let loadingCandidates = $state(false);
  const selectedProviderType = $derived(connections.find(connection => connection.id === selectedConnectionId)?.provider_type);

  // Release form fields (snapshot of milestone at open; user-edited thereafter)
  // svelte-ignore state_referenced_locally
  let tagName = $state(sanitizeTagName(milestone?.name ?? ''));
  // svelte-ignore state_referenced_locally
  let releaseName = $state(milestone?.name ?? '');
  // svelte-ignore state_referenced_locally
  let releaseBody = $state(milestone?.description ?? '');
  let targetCommitish = $state('');
  let isDraft = $state(false);
  let isPrerelease = $state(false);
  let idempotencyKey = $state(null);

  function sanitizeTagName(name) {
    return 'v' + (name ?? '')
      .toLowerCase()
      .replace(/[^a-z0-9._-]/g, '-')
      .replace(/-+/g, '-')
      .replace(/^-+|-+$/g, '')
      .substring(0, 50);
  }

  onMount(async () => {
    await Promise.all([
      loadConnections(),
      ai.status().then(s => { aiAvailable = s?.available ?? false; }).catch(() => {})
    ]);
  });

  async function loadConnections() {
    loading = true;
    try {
      connections = await loadMilestoneReleaseConnections(workspaceId);

      if (connections.length === 1) {
        selectedConnectionId = connections[0].id;
        await loadRepositories(selectedConnectionId);
      }
    } catch (err) {
      console.error('Failed to load SCM connections:', err);
      errorToast('Failed to load SCM connections.');
    } finally {
      loading = false;
    }
  }

  async function loadRepositories(connectionId) {
    if (!connectionId) {
      repositories = [];
      selectedRepository = '';
      return;
    }
    loadingRepos = true;
    const conn = connections.find(c => c.id === connectionId);
    const wsId = conn?._workspaceId ?? workspaceId;
    if (!wsId) {
      repositories = [];
      loadingRepos = false;
      return;
    }
    try {
      const repos = await workspaceSCM.getLinkedRepos(wsId, connectionId) || [];
      repositories = repos;
      if (repos.length === 1) {
        selectedRepository = repos[0].repository_name ?? '';
        await loadReleaseCandidates(selectedRepository);
      } else {
        selectedRepository = '';
      }
    } catch (err) {
      console.error('Failed to load repositories:', err);
      repositories = [];
    } finally {
      loadingRepos = false;
    }
  }

  async function loadReleaseCandidates(repositoryName) {
    releaseCandidates = [];
    if (releaseMode !== 'attach' || !repositoryName) return;
    const repository = repositories.find(repo => repo.repository_name === repositoryName);
    if (!repository?.id) return;
    loadingCandidates = true;
    try {
      releaseCandidates = await workspaceSCM.getReleaseCandidates(repository.id) || [];
      if (releaseCandidates.length === 1) tagName = releaseCandidates[0].tag_name;
    } catch (err) {
      console.error('Failed to load release candidates:', err);
      errorToast(err.message || 'Failed to load existing tags and releases.');
    } finally {
      loadingCandidates = false;
    }
  }

  async function handleReleaseModeChange(mode) {
    if (mode === 'attach') {
      await loadReleaseCandidates(selectedRepository);
    } else {
      releaseCandidates = [];
    }
  }

  async function handleConnectionChange(connection) {
    await loadRepositories(connection?.id ?? null);
  }

  function getConnectionLabel(conn) {
    const base = conn.name ?? conn.provider_name ?? `Connection ${conn.id}`;
    return conn._workspaceName ? `${base} (${conn._workspaceName})` : base;
  }

  const canSubmit = $derived(
    !submitting &&
    tagName.trim().length > 0 &&
    (!selectedConnectionId || selectedRepository.length > 0) &&
    (releaseMode !== 'attach' || releaseCandidates.some(candidate => candidate.tag_name === tagName))
  );

  async function generateNotes() {
    if (generatingNotes) return;
    generatingNotes = true;
    generateError = null;
    try {
      const result = await ai.generateReleaseNotes(milestone.id);
      if (result?.tag_name) tagName = result.tag_name;
      if (result?.name) releaseName = result.name;
      if (result?.notes) releaseBody = result.notes;
    } catch (err) {
      generateError = err.message || 'Failed to generate release notes.';
    } finally {
      generatingNotes = false;
    }
  }

  async function submit() {
    if (!canSubmit) return;
    submitting = true;

    try {
      const payload = {
        mode: releaseMode,
        tag_name: tagName.trim(),
        name: releaseName.trim(),
        body: releaseBody.trim(),
        is_draft: selectedProviderType === 'gitlab' ? false : isDraft,
        is_prerelease: selectedProviderType === 'gitlab' ? false : isPrerelease,
        target_commitish: targetCommitish.trim()
      };

      if (selectedConnectionId) {
        payload.connection_id = selectedConnectionId;
        payload.repository = selectedRepository;
        payload.repository_id = repositories.find(repo => repo.repository_name === selectedRepository)?.id;
      }

      idempotencyKey ??= createId();
      const updatedMilestone = await milestones.release(milestone.id, payload, idempotencyKey);
      successToast(
        releaseMode === 'attach'
          ? `Attached ${tagName.trim()} to the milestone.`
          : updatedMilestone.latest_release?.scm_release_url
          ? `Release created at ${updatedMilestone.latest_release.scm_release_url}`
          : 'Milestone marked as completed.',
        'Released'
      );
      onreleased?.(updatedMilestone);
    } catch (err) {
      console.error('Failed to release milestone:', err);
      errorToast(err.message || 'Failed to create release.', 'Release failed');
    } finally {
      submitting = false;
    }
  }

  function cancel() {
    onclose?.();
  }
</script>

<div class="flex flex-col min-h-0 flex-1 overflow-y-auto p-6 space-y-4">
  <div class="flex items-center gap-2 pb-2 border-b" style="border-color: var(--ds-border);">
    <Tag class="w-5 h-5" style="color: var(--ds-text-subtle);" />
    <h2 class="text-base font-medium" style="color: var(--ds-text);">{t('migratedCopy.milestoneReleaseModal.releaseMilestone')}</h2>
  </div>

  {#if hasExistingRelease}
    <AlertBox variant="warning" message="This milestone already has a release. Creating another will add a new release to the SCM provider." />
  {/if}

  {#if loading}
    <StateDisplay type="loading" message="Loading SCM connections…" />
  {:else}
    <!-- SCM Connection -->
    {#if connections.length > 0}
      <div>
        <FormField class="contents">
        <Label>{t('migratedCopy.milestoneReleaseModal.scmConnection')} <span style="color: var(--ds-text-subtle);">({t('common.optional')})</span></Label>
        <BasePicker
          bind:value={selectedConnectionId}
          items={connections}
          placeholder={t('migratedCopy.milestoneReleaseModal.selectAConnection')}
          allowClear={true}
          getValue={(c) => c.id}
          getLabel={getConnectionLabel}
          onSelect={handleConnectionChange}
        />
        </FormField>
      </div>

      <!-- Repository -->
      {#if selectedConnectionId}
        <div>
          <Label>{t('actions.preview.repository')}</Label>
          {#if loadingRepos}
            <StateDisplay type="loading" inline message="Loading repositories…" class="py-2 text-sm" />
          {:else if repositories.length === 0}
            <p class="text-sm py-2" style="color: var(--ds-text-subtle);">{t('migratedCopy.milestoneReleaseModal.noLinkedRepositoriesFoundForThisConnection')}</p>
          {:else}
            <BasePicker
              bind:value={selectedRepository}
              items={repositories}
              placeholder={t('issueSync.selectRepository')}
              getValue={(r) => r.repository_name ?? ''}
              getLabel={(r) => r.repository_name ?? ''}
              onSelect={(repository) => loadReleaseCandidates(repository.repository_name)}
            />
          {/if}
        </div>
      {/if}

      {#if selectedConnectionId && selectedRepository}
        <div>
          <FormField class="contents">
          <Label>{t('migratedCopy.milestoneReleaseModal.releaseAction')}</Label>
          <BasePicker
            bind:value={releaseMode}
            items={[
              { value: 'create', label: 'Create a new SCM release' },
              { value: 'attach', label: 'Attach an existing tag or release' }
            ]}
            getValue={(item) => item.value}
            getLabel={(item) => item.label}
            onSelect={(item) => handleReleaseModeChange(item.value)}
          />
          </FormField>
        </div>
      {/if}
    {:else}
      <p class="text-sm" style="color: var(--ds-text-subtle);">
        {t('migratedCopy.milestoneReleaseModal.noScmConnectionsAvailableTheMilestoneWillBeMarkedAsCompletedWithoutCre')}
      </p>
    {/if}

    <!-- Tag Name -->
    <div>
      <Label required>{releaseMode === 'attach' ? 'Existing tag or release' : 'Tag Name'}</Label>
      {#if releaseMode === 'attach'}
        {#if loadingCandidates}
          <StateDisplay type="loading" inline message="Loading tags and releases…" class="py-2 text-sm" />
        {:else if releaseCandidates.length === 0}
          <p class="text-sm py-2" style="color: var(--ds-text-subtle);">{t('migratedCopy.milestoneReleaseModal.noTagsOrReleasesWereFoundInThisRepository')}</p>
        {:else}
          <BasePicker
            bind:value={tagName}
            items={releaseCandidates}
            placeholder={t('migratedCopy.milestoneReleaseModal.selectATagOrRelease')}
            getValue={(candidate) => candidate.tag_name}
            getLabel={(candidate) => `${candidate.tag_name} · ${candidate.release ? 'release' : 'tag'}`}
          />
        {/if}
      {:else}
        <Input
          type="text"
          bind:value={tagName}
          placeholder="v1.0.0"
          size="small"
        />
      {/if}
    </div>

    <!-- Release Title -->
    {#if releaseMode === 'create'}
    <div>
      <TextField
        label={t('migratedCopy.milestoneReleaseModal.releaseTitle')}
        type="text"
        placeholder={t('migratedCopy.milestoneReleaseModal.releaseTitle')}
        size="small"
        bind:value={releaseName}
      />
    </div>

    <!-- Release Notes -->
    <div>
      <div class="flex items-center gap-2 mb-1">
        <Label class="mb-0">{t('settings.aiFeatures.features.release_notes.name')}</Label>
        {#if aiAvailable}
          <button
            type="button"
            onclick={generateNotes}
            disabled={generatingNotes}
            class="flex items-center gap-1 px-2 py-0.5 text-xs rounded border transition-opacity"
            style="color: var(--ds-text-subtle); border-color: var(--ds-border); background: var(--ds-background); opacity: {generatingNotes ? 0.5 : 1};"
            title={t('migratedCopy.milestoneReleaseModal.generateReleaseNotesWithAi')}
          >
            {#if generatingNotes}
              <Spinner size="sm" />
            {:else}
              <IconMessageChatbot class="w-3 h-3" />
            {/if}
            <span>{generatingNotes ? 'Generating…' : 'Generate'}</span>
          </button>
        {/if}
      </div>
      {#if generateError}
        <p class="text-xs mb-1" style="color: var(--ds-text-danger, #dc2626);">{generateError}</p>
      {/if}
      <Textarea
        bind:value={releaseBody}
        placeholder={t('migratedCopy.milestoneReleaseModal.describeTheChangesInThisRelease')}
        rows={20}
      />
    </div>

    <!-- Target Branch (optional) -->
    {#snippet targetBranchLabel()}
      {t('migratedCopy.milestoneReleaseModal.targetBranch')} <span style="color: var(--ds-text-subtle);">({t('common.optional')})</span>
    {/snippet}
    <TextField
      labelSnippet={targetBranchLabel}
      type="text"
      bind:value={targetCommitish}
      placeholder="main"
      size="small"
    />

    <!-- Draft / Pre-release checkboxes -->
    {#if selectedProviderType === 'gitlab'}
      <p class="text-xs" style="color: var(--ds-text-subtle);">{t('migratedCopy.milestoneReleaseModal.gitlabReleasesArePublishedDirectlyAndDoNotExposeDraftOrPreReleaseState')}</p>
    {:else}
      <div class="flex items-center gap-6">
        <Checkbox bind:checked={isDraft} label={t('testing.draft')} size="small" />
        <Checkbox bind:checked={isPrerelease} label={t('migratedCopy.milestoneDetail.preRelease')} size="small" />
      </div>
    {/if}
    {/if}
  {/if}
</div>

<DialogFooter
  onCancel={cancel}
  onConfirm={submit}
  confirmLabel={submitting ? 'Releasing…' : 'Release'}
  cancelLabel={t('common.cancel')}
  loading={submitting}
  disabled={!canSubmit || loading}
/>
