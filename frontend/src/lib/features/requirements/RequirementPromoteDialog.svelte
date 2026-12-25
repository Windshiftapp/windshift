<script>
  import Modal from '../../dialogs/Modal.svelte';
  import ModalHeader from '../../dialogs/ModalHeader.svelte';
  import DialogFooter from '../../dialogs/DialogFooter.svelte';
  import Checkbox from '../../components/Checkbox.svelte';
  import FormField from '../../components/FormField.svelte';
  import Select from '../../components/Select.svelte';
  import UserPicker from '../../pickers/UserPicker.svelte';
  import Spinner from '../../components/Spinner.svelte';
  import { t } from '../../stores/i18n.svelte.js';
  import { RequirementPromoteController } from './requirementPromoteController.svelte.js';

  let {
    workspaceId,
    pageId,
    open = $bindable(false),
    onPromoted = () => {},
  } = $props();

  const promo = new RequirementPromoteController({
    getWorkspaceId: () => workspaceId,
    getPageId: () => pageId,
    getOpen: () => open,
    setOpen: (value) => { open = value; },
    onPromoted: (promoted) => onPromoted(promoted),
  });

  $effect(() => promo.sync());
</script>

<Modal bind:isOpen={open} maxWidth="max-w-md">
  <ModalHeader title={t('requirements.promote')} onclose={() => (open = false)} />
  <div class="flex flex-col gap-4 p-4">
    {#if promo.pageLoading}
      <div class="flex justify-center py-2"><Spinner /></div>
    {/if}
    {#if promo.error}
      <p class="text-sm text-[var(--ds-text-danger)]">{promo.error}</p>
    {/if}
    <FormField label={t('requirements.fieldType')} required>
      <Select bind:value={promo.requirementType} options={promo.typeOptions} disabled={promo.pageLoading || promo.saving} />
    </FormField>
    <FormField label={t('requirements.fieldStatus')}>
      <Select bind:value={promo.status} options={promo.statusOptions} disabled={promo.pageLoading || promo.saving} />
    </FormField>
    <FormField label={t('requirements.fieldOwner')}>
      <UserPicker bind:value={promo.ownerId} {workspaceId} disabled={promo.pageLoading || promo.saving} />
    </FormField>
    {#if !promo.pageLoading && promo.pageIsEmpty}
      <Checkbox
        bind:checked={promo.insertTemplate}
        label={t('requirements.templates.insertOnPromote')}
        disabled={promo.saving}
      />
    {/if}
  </div>
  <DialogFooter
    cancelLabel={t('common.cancel')}
    confirmLabel={t('requirements.promote')}
    confirmDisabled={promo.saving || promo.pageLoading || !promo.types.length}
    loading={promo.saving}
    onCancel={() => (open = false)}
    onConfirm={() => promo.submit()}
  />
</Modal>
