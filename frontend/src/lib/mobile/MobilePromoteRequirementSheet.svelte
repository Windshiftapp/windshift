<script>
  import Loader from '@lucide/svelte/icons/loader';
  import { getAssignableUsers } from '../api/users.js';
  import NativeSelect from '../components/NativeSelect.svelte';
  import MobileSheet from './MobileSheet.svelte';
  import MobileOptionSheet from './MobileOptionSheet.svelte';
  import { t } from '../stores/i18n.svelte.js';
  import { formatRequirementOwnerLabel } from '../features/requirements/requirementFormHelpers.js';
  import { RequirementPromoteController } from '../features/requirements/requirementPromoteController.svelte.js';

  let {
    workspaceId,
    pageId,
    isOpen = $bindable(false),
    onPromoted = () => {},
  } = $props();

  let assignableUsers = $state([]);
  let assignableLoading = $state(false);
  let ownerSheetOpen = $state(false);

  const promo = new RequirementPromoteController({
    getWorkspaceId: () => workspaceId,
    getPageId: () => pageId,
    getOpen: () => isOpen,
    setOpen: (value) => { isOpen = value; },
    onPromoted: (promoted) => onPromoted(promoted),
    onOpen: () => { void loadAssignableUsers(); },
    onClose: () => { ownerSheetOpen = false; },
  });

  $effect(() => promo.sync());

  const ownerLabel = $derived.by(() => {
    if (!promo.ownerId) return t('requirements.mobile.ownerUnset');
    const user = assignableUsers.find((u) => u.id === promo.ownerId);
    return formatRequirementOwnerLabel(user) || `#${promo.ownerId}`;
  });

  async function loadAssignableUsers() {
    assignableLoading = true;
    try {
      assignableUsers = (await getAssignableUsers(workspaceId)) ?? [];
    } catch {
      assignableUsers = [];
    } finally {
      assignableLoading = false;
    }
  }
</script>

<MobileSheet bind:isOpen title={t('requirements.promote')} dataTestid="mobile-promote-requirement-sheet">
  <div class="promote-form">
    {#if promo.pageLoading}
      <div class="loading"><Loader class="spin" size={20} /></div>
    {/if}
    {#if promo.error}
      <p class="error">{promo.error}</p>
    {/if}

    <label class="field">
      <span>{t('requirements.fieldType')}</span>
      <NativeSelect
        bind:value={promo.requirementType}
        disabled={promo.pageLoading || promo.saving}
        options={promo.typeOptions.map((opt) => ({ value: opt.value, label: opt.label }))}
        dataTestid="mobile-promote-requirement-type"
      />
    </label>

    <label class="field">
      <span>{t('requirements.fieldStatus')}</span>
      <NativeSelect
        bind:value={promo.status}
        disabled={promo.pageLoading || promo.saving}
        options={promo.statusOptions.map((opt) => ({ value: opt.value, label: opt.label }))}
        dataTestid="mobile-promote-requirement-status"
      />
    </label>

    <label class="field">
      <span>{t('requirements.fieldOwner')}</span>
      <button
        class="owner-btn"
        type="button"
        onclick={() => (ownerSheetOpen = true)}
        disabled={promo.pageLoading || promo.saving}
        data-testid="mobile-promote-requirement-owner"
      >
        {ownerLabel}
      </button>
    </label>

    {#if !promo.pageLoading && promo.pageIsEmpty}
      <label class="checkbox-row">
        <input type="checkbox" bind:checked={promo.insertTemplate} disabled={promo.saving} />
        <span>{t('requirements.templates.insertOnPromote')}</span>
      </label>
    {/if}

    <div class="actions">
      <button class="btn secondary" type="button" onclick={() => (isOpen = false)} disabled={promo.saving}>
        {t('common.cancel')}
      </button>
      <button class="btn primary" type="button" onclick={() => promo.submit()} disabled={promo.saving || promo.pageLoading || !promo.types.length}>
        {#if promo.saving}<Loader class="spin" size={16} />{/if}
        {t('requirements.promote')}
      </button>
    </div>
  </div>
</MobileSheet>

<MobileOptionSheet
  bind:isOpen={ownerSheetOpen}
  title={t('requirements.fieldOwner')}
  options={assignableUsers}
  getValue={(user) => user.id}
  getLabel={(user) => formatRequirementOwnerLabel(user) || `#${user.id}`}
  selectedValue={promo.ownerId}
  allowClear
  clearLabel={t('requirements.mobile.ownerUnset')}
  loading={assignableLoading}
  emptyText={t('requirements.mobile.ownerUnset')}
  onSelect={(user) => {
    promo.ownerId = user.id;
    ownerSheetOpen = false;
  }}
  onClear={() => {
    promo.ownerId = null;
    ownerSheetOpen = false;
  }}
  dataTestid="mobile-promote-requirement-owner-sheet"
/>

<style>
  .promote-form {
    display: flex;
    flex-direction: column;
    gap: 0.875rem;
    padding: 0 0.25rem 0.5rem;
  }

  .loading {
    display: flex;
    justify-content: center;
    padding: 0.5rem 0;
  }

  .error {
    margin: 0;
    font-size: 0.875rem;
    color: var(--ds-text-danger);
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    font-size: 0.8125rem;
    color: var(--ds-text-subtle);
  }

  .owner-btn {
    width: 100%;
    text-align: left;
    border: 1px solid var(--ds-border);
    border-radius: var(--radius-lg, 8px);
    background: var(--ds-surface);
    color: var(--ds-text);
    padding: 0.625rem 0.75rem;
    font-size: 0.9375rem;
  }

  .checkbox-row {
    display: flex;
    align-items: flex-start;
    gap: 0.5rem;
    font-size: 0.875rem;
    color: var(--ds-text);
  }

  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 0.5rem;
    padding-top: 0.25rem;
  }

  .btn {
    border: none;
    border-radius: var(--radius-lg, 8px);
    padding: 0.625rem 0.875rem;
    font-size: 0.9375rem;
    cursor: pointer;
  }

  .btn.secondary {
    background: var(--ds-surface-raised);
    color: var(--ds-text);
  }

  .btn.primary {
    background: var(--ds-interactive);
    color: var(--ds-text-inverse, #fff);
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
  }

  .btn:disabled {
    opacity: 0.6;
    cursor: not-allowed;
  }

  :global(.spin) {
    animation: spin 1s linear infinite;
  }
  @keyframes spin {
    to {
      transform: rotate(360deg);
    }
  }
</style>
