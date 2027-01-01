<script>
  import FormField from '../../components/FormField.svelte';
  import { onMount } from 'svelte';
  import { configurationSets, itemTypes as itemTypesApi } from '../../api/configuration.js';
  import { requestTypes } from '../../api/channels.js';
  import { t } from '../../stores/i18n.svelte.js';
  import { errorToast, surfaceError } from '../../stores/toasts.svelte.js';
  import Modal from '../../dialogs/Modal.svelte';
  import ModalHeader from '../../dialogs/ModalHeader.svelte';
  import Label from '../../components/Label.svelte';
  import DialogFooter from '../../dialogs/DialogFooter.svelte';
  import BasePicker from '../../pickers/BasePicker.svelte';
  import WorkspacePicker from '../../pickers/WorkspacePicker.svelte';
  import DescriptionText from '../../components/DescriptionText.svelte';
	import TextField from '../../components/TextField.svelte';

  let {
    isOpen = $bindable(false),
    channelId = null,
    onPrepare = async () => {},
    onCreated = () => {},
    onClose = () => {},
  } = $props();

  let submitting = $state(false);
  let itemTypes = $state([]);
  let workspace = $state(null);
  let configSets = $state(null);

  let formData = $state({
    name: '',
    description: '',
    icon: 'FileText',
    color: '#6b7280',
    item_type_id: null,
  });
  const submitDisabled = $derived(!formData.name.trim() || !workspace || !formData.item_type_id || submitting);

  onMount(async () => {
    try {
      const allConfigSets = await configurationSets.getAll();
      configSets = allConfigSets?.configuration_sets || [];
    } catch (err) {
      surfaceError(err, { context: 'loadFormConfigurationSets' });
    }
  });

  $effect(() => {
    if (isOpen) {
      formData = {
        name: '',
        description: '',
        icon: 'FileText',
        color: '#6b7280',
        item_type_id: null,
      };
      workspace = null;
      itemTypes = [];
    }
  });

  $effect(() => {
    itemTypes = [];
    formData.item_type_id = null;
    if (!workspace || (!workspace.configuration_set_id && !configSets)) return;
    const configSetId = workspace.configuration_set_id || configSets.find(cs => cs.is_default)?.id;
    const filters = configSetId ? { configuration_set_id: configSetId } : {};
    let current = true;
    itemTypesApi.getAll(filters).then(types => {
      if (current) itemTypes = types;
    }).catch(err => {
      if (current) surfaceError(err, { context: 'loadFormItemTypes' });
    });
    return () => { current = false; };
  });

  async function handleSubmit() {
    const workspaceId = workspace?.id;
    if (submitting || !workspaceId) return;
    if (!formData.name.trim()) {
      errorToast(t('forms.formNameRequired', 'Name is required'));
      return;
    }
    if (!formData.item_type_id) {
      errorToast(t('forms.selectItemType', 'Please select an item type'));
      return;
    }

    try {
      submitting = true;
      const request = {
        name: formData.name.trim(),
        description: formData.description.trim(),
        icon: formData.icon,
        color: formData.color,
        item_type_id: formData.item_type_id,
        workspace_id: workspaceId,
        is_active: true,
      };
      await onPrepare(workspaceId);
      await requestTypes.create(channelId, request);
      handleClose();
      onCreated();
    } catch (err) {
      console.error('Failed to create form:', err);
      errorToast(err.message || t('common.error'));
    } finally {
      submitting = false;
    }
  }

  function handleClose() {
    isOpen = false;
    onClose();
  }
</script>

<Modal
  bind:isOpen
  onclose={handleClose}
  onSubmit={handleSubmit}
  {submitDisabled}
  maxWidth="max-w-lg"
  autoFocus={true}
>
  {#snippet children(submitHint)}
    <!-- Header -->
    <ModalHeader title={t('forms.createForm')} showCloseButton={false} />

    <!-- Content -->
    <div class="p-6 space-y-4">
      <div>
        <TextField
          label={t('forms.formName')}
          id="form-name"
          required
          labelColor="default"
          placeholder={t('forms.formNamePlaceholder')}
          bind:value={formData.name}
        />
        <DescriptionText>
          {t('migratedCopy.createFormModal.thePublicFacingNamePeopleUseToChooseThisForm')}
        </DescriptionText>
      </div>

      <div>
        <FormField class="contents" requiredMark>
        <Label color="default" required class="mb-2">{t('channel.targetWorkspace')}</Label>
        <WorkspacePicker
          id="form-workspace"
          multiple={false}
          value={workspace?.id ?? null}
          onSelect={(selected) => workspace = selected}
          placeholder={t('channel.selectWorkspace')}
          optionTestid={(option) => `form-workspace-${option.value}`}
        />
        </FormField>
        <DescriptionText>
          {t('migratedCopy.createFormModal.everyResponseToThisFormCreatesAWorkItemInThisWorkspace')}
        </DescriptionText>
      </div>

      <div>
        <FormField class="contents" requiredMark>
        <Label color="default" required class="mb-2">{t('forms.createsItemType')}</Label>
        <BasePicker
          id="form-item-type"
          bind:value={formData.item_type_id}
          items={itemTypes}
          placeholder={t('forms.selectItemType')}
          getValue={(item) => item.id}
          getLabel={(item) => item.name}
          optionTestid={(option) => `form-item-type-${option.value}`}
          disabled={!workspace}
        />
        </FormField>
        {#if !workspace}
          <DescriptionText>
            {t('channel.selectWorkspaceFirst')}
          </DescriptionText>
        {:else}
          <DescriptionText>
            {t('migratedCopy.createFormModal.thisDeterminesTheWorkflowFieldsAndItemTypeCreatedByEachResponse')}
          </DescriptionText>
        {/if}
      </div>
    </div>

    <!-- Footer -->
    <DialogFooter
      onCancel={handleClose}
      onConfirm={handleSubmit}
      confirmLabel={t('forms.createForm')}
      confirmTestid="form-create-confirm"
      disabled={submitDisabled}
      showKeyboardHint={true}
      confirmKeyboardHint={submitHint}
    />
  {/snippet}
</Modal>
