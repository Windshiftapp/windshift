<script>
  import FormField from '../../components/FormField.svelte';
  import { onMount } from 'svelte';
  import IconTrash from '@tabler/icons-svelte-runes/icons/trash';
  import IconPlus from '@tabler/icons-svelte-runes/icons/plus';
  import IconDeviceFloppy from '@tabler/icons-svelte-runes/icons/device-floppy';
  import IconSettings from '@tabler/icons-svelte-runes/icons/settings';
  import IconForms from '@tabler/icons-svelte-runes/icons/forms';
  import IconEye from '@tabler/icons-svelte-runes/icons/eye';
  import IconExternalLink from '@tabler/icons-svelte-runes/icons/external-link';
  import { t } from '../../stores/i18n.svelte.js';
  import {
    configurationSets,
    customFields as customFieldsApi,
    itemTypes as itemTypesApi,
  } from '../../api/configuration.js';
  import { workspacesStore } from '../../stores/workspaces.svelte.js';
  import { formBuilderStore } from '../../stores/formBuilderStore.svelte.js';
  import { errorToast, successToast } from '../../stores/toasts.svelte.js';
  import { confirm } from '../../composables/useConfirm.js';
  import Button from '../../components/Button.svelte';
  import BackButton from '../../components/BackButton.svelte';
  import EmptyState from '../../components/EmptyState.svelte';
  import Checkbox from '../../components/Checkbox.svelte';
  import Label from '../../components/Label.svelte';
  import Spinner from '../../components/Spinner.svelte';
  import BasePicker from '../../pickers/BasePicker.svelte';
  import IconSelector from '../../pickers/IconSelector.svelte';
  import DescriptionText from '../../components/DescriptionText.svelte';
  import CopyButton from '../../components/CopyButton.svelte';
  import { publicBaseURL } from '../../runtime/contextPath.js';
  import FormDesigner from '../forms/FormDesigner.svelte';
  import FormPreviewModal from './FormPreviewModal.svelte';
	import TextField from '../../components/TextField.svelte';
	import TextareaField from '../../components/TextareaField.svelte';

  let {
    channelId,
    channelSlug = '',
    channelWorkspaceIds = [],
    channelBrandColor = '#14b8a6',
    onBack = () => {},
    onCreateForm = null,
    onOpenSettings = () => {},
    embedded = true,
  } = $props();

  let saving = $state(false);
  let savingRouting = $state(false);
  let showSettings = $state(false);
  let showPreview = $state(false);
  let previewCustomFieldDefinitions = $state([]);
  let directFormUrl = $derived(
    formBuilderStore.editingForm && channelSlug
      ? `${publicBaseURL()}/forms/${channelSlug}/${formBuilderStore.editingForm.id}`
      : ''
  );

  // Routing-metadata editing (workspace / item type / identity).
  let availableWorkspaces = $state([]);
  let routingItemTypes = $state([]);
  let configSets = [];

  onMount(async () => {
    await formBuilderStore.loadForms(channelId);
    try {
      const [allConfigSets, customFields] = await Promise.all([
        configurationSets.getAll(),
        customFieldsApi.getAll(),
      ]);
      const allWorkspaces = await workspacesStore.load();
      configSets = allConfigSets?.configuration_sets || [];
      previewCustomFieldDefinitions = customFields || [];
      availableWorkspaces = (channelWorkspaceIds && channelWorkspaceIds.length > 0)
        ? allWorkspaces.filter(ws => channelWorkspaceIds.includes(ws.id))
        : allWorkspaces;
    } catch (err) {
      console.error('Failed to load workspaces for routing:', err);
    }
  });

  onMount(() => {
    function warnBeforeUnload(event) {
      if (!formBuilderStore.hasUnsavedChanges) return;
      event.preventDefault();
      event.returnValue = '';
    }
    window.addEventListener('beforeunload', warnBeforeUnload);
    return () => window.removeEventListener('beforeunload', warnBeforeUnload);
  });

  // Reload selectable item types when the routing workspace changes, scoped to
  // that workspace's configuration set (mirrors CreateFormModal). Only clears
  // item_type_id when the current selection isn't valid in the new workspace,
  // so editing an existing form doesn't wipe its item type on initial load.
  $effect(() => {
    const wsId = formBuilderStore.routingMeta.workspace_id;
    if (!wsId) {
      routingItemTypes = [];
      return;
    }
    const ws = availableWorkspaces.find(w => w.id === wsId);
    let configSetId = ws?.configuration_set_id;
    if (!configSetId) {
      const defaultCs = configSets.find(cs => cs.is_default);
      if (defaultCs) configSetId = defaultCs.id;
    }
    const filters = configSetId ? { configuration_set_id: configSetId } : {};
    const requestedWsId = wsId;
    itemTypesApi.getAll(filters).then(types => {
      if (formBuilderStore.routingMeta.workspace_id !== requestedWsId) return;
      routingItemTypes = types;
      const current = formBuilderStore.routingMeta.item_type_id;
      if (current && !types.some(ty => ty.id === current)) {
        formBuilderStore.routingMeta.item_type_id = null;
      }
    }).catch(err => {
      if (formBuilderStore.routingMeta.workspace_id !== requestedWsId) return;
      console.error('Failed to load item types for routing:', err);
      routingItemTypes = [];
    });
  });

  async function handleSaveRouting() {
    const meta = formBuilderStore.routingMeta;
    if (!meta.name.trim()) {
      errorToast(t('forms.formNameRequired', 'Name is required'));
      return;
    }
    if (!meta.workspace_id || !meta.item_type_id) {
      errorToast(t('forms.selectItemType', 'Please select an item type'));
      return;
    }
    try {
      savingRouting = true;
      await formBuilderStore.saveRoutingMetadata();
      successToast(t('common.saved'));
    } catch (err) {
      errorToast(err.message || t('common.error'));
    } finally {
      savingRouting = false;
    }
  }

  async function handleSave() {
    const titleError = formBuilderStore.titleValidationError;
    if (titleError) {
      errorToast(titleError);
      return;
    }
    try {
      saving = true;
      if (formBuilderStore.hasUnsavedRoutingChanges) {
        await formBuilderStore.saveRoutingMetadata();
      }
      await formBuilderStore.saveFormFields();
      await formBuilderStore.saveFormConfig();
      successToast(t('common.saved'));
    } catch (err) {
      errorToast(err.message || t('common.error'));
    } finally {
      saving = false;
    }
  }

  async function handleBack() {
    if (formBuilderStore.showFieldEditor) {
      if (formBuilderStore.hasUnsavedChanges) {
        const discard = await confirm({
          title: 'Discard unsaved form changes?',
          message: 'Your field and per-form setting changes have not been saved.',
          confirmText: 'Discard changes',
          variant: 'danger',
        });
        if (!discard) return;
      }
      formBuilderStore.cancelFieldEditor();
    } else {
      onBack();
    }
  }

  async function handleDeleteForm(form, event) {
    event.stopPropagation();
    const ok = await confirm({
      title: t('forms.deleteForm'),
      message: t('forms.confirmDeleteForm', { name: form.name }),
      confirmText: t('forms.deleteForm'),
      variant: 'danger',
    });
    if (!ok) return;
    try {
      await formBuilderStore.deleteForm(form.id);
      successToast(t('forms.formDeleted'));
    } catch (err) {
      errorToast(err.message || t('common.error'));
    }
  }

</script>

<div class="h-full flex flex-col">
  <!-- Header (shown when embedded or when in field editor) -->
  {#if embedded || formBuilderStore.showFieldEditor}
  <div class="px-6 py-4 border-b flex items-center justify-between" style="border-color: var(--ds-border);">
    <div class="flex items-center gap-3">
      <BackButton onclick={handleBack} tooltip={t('common.back')} class="p-1" />
      <div>
        <h3 class="text-lg font-medium" style="color: var(--ds-text);">
          {#if formBuilderStore.showFieldEditor}
            {formBuilderStore.editingForm?.name} - {t('forms.builder.title')}
          {:else}
            {t('forms.title')}
          {/if}
        </h3>
        {#if formBuilderStore.showFieldEditor}
          <p class="text-xs" style="color: {formBuilderStore.hasUnsavedChanges ? 'var(--ds-text-warning)' : 'var(--ds-text-subtle)'};">
            {formBuilderStore.hasUnsavedChanges
              ? 'Unsaved changes'
              : 'All changes saved'}
          </p>
        {/if}
      </div>
    </div>
    {#if formBuilderStore.showFieldEditor}
      <div class="flex items-center gap-2">
        <Button
          onclick={() => showPreview = true}
          variant="default"
          size="small"
          icon={IconEye}
          dataTestid="form-builder-preview-btn"
        >
          {t('common.preview')}
        </Button>
        {#if directFormUrl}
          <CopyButton text={directFormUrl} size="sm" label="Copy link" />
          <Button
            onclick={() => window.open(directFormUrl, '_blank', 'noopener')}
            variant="default"
            size="small"
            icon={IconExternalLink}
            dataTestid="form-builder-open-btn"
          >
            {t('channel.openForm')}
          </Button>
        {:else}
          <Button
            onclick={onOpenSettings}
            variant="default"
            size="small"
            icon={IconExternalLink}
            dataTestid="form-builder-configure-slug-btn"
          >
            {t('migratedCopy.formBuilder.setPublicUrl')}
          </Button>
        {/if}
        <Button
          onclick={() => showSettings = !showSettings}
          variant="default"
          size="small"
          icon={IconSettings}
          dataTestid="form-builder-settings-btn"
        >
          {t('forms.settings.title')}
        </Button>
        <Button
          onclick={handleSave}
          variant="primary"
          size="small"
          icon={IconDeviceFloppy}
          disabled={saving || !!formBuilderStore.titleValidationError}
          dataTestid="form-builder-save-btn"
        >
          {saving ? t('common.saving') : t('common.save')}
        </Button>
      </div>
    {/if}
  </div>
  {/if}

  {#if formBuilderStore.loading}
    <div class="flex-1 flex items-center justify-center">
      <Spinner />
    </div>
  {:else if formBuilderStore.showFieldEditor}
    {#if showSettings}
      <div class="flex-1 overflow-y-auto p-6">
        <div class="max-w-xl mx-auto space-y-4">
            <!-- Routing metadata: identity + where submissions are created -->
            <h4 class="text-sm font-medium" style="color: var(--ds-text);">{t('forms.routing.title')}</h4>
            <DescriptionText>
              {t('migratedCopy.formBuilder.eachResponseCreatesAWorkItemInTheSelectedTargetWorkspaceUsingTheSelect')}
            </DescriptionText>

            <div>
              <TextField
                label={t('forms.formName')}
                id="form-routing-name"
                required
                labelColor="default"
                placeholder={t('forms.formNamePlaceholder')}
                bind:value={formBuilderStore.routingMeta.name}
              />
            </div>

            <div>
              <TextareaField
                label={t('forms.formDescription')}
                labelColor="default"
                rows={2}
                placeholder={t('forms.formDescriptionPlaceholder')}
                bind:value={formBuilderStore.routingMeta.description}
              />
            </div>

            <div>
              <IconSelector
                bind:selectedIcon={formBuilderStore.routingMeta.icon}
                bind:selectedColor={formBuilderStore.routingMeta.color}
                label={t('portal.iconAndColor')}
                compact
              />
            </div>

            <div>
              <FormField class="contents" requiredMark>
              <Label color="default" required class="mb-2">{t('channel.targetWorkspace')}</Label>
              <BasePicker
                id="form-routing-workspace"
                bind:value={formBuilderStore.routingMeta.workspace_id}
                items={availableWorkspaces}
                placeholder={t('channel.selectWorkspace')}
                getValue={(item) => item.id}
                getLabel={(item) => item.name}
                optionTestid={(opt) => `form-routing-ws-${opt.value}`}
                disabled
              />
              </FormField>
            </div>

            <div>
              <FormField class="contents" requiredMark>
              <Label color="default" required class="mb-2">{t('forms.createsItemType')}</Label>
              <BasePicker
                id="form-routing-itemtype"
                bind:value={formBuilderStore.routingMeta.item_type_id}
                items={routingItemTypes}
                placeholder={t('forms.selectItemType')}
                getValue={(item) => item.id}
                getLabel={(item) => item.name}
                disabled
                optionTestid={(opt) => `form-routing-it-${opt.value}`}
              />
              </FormField>
              <DescriptionText>{t('portal.bindingLocked', 'Fixed after creation. Delete and recreate the request type to change it.')}</DescriptionText>
            </div>

            <Button
              onclick={handleSaveRouting}
              variant="primary"
              size="small"
              icon={IconDeviceFloppy}
              dataTestid="form-routing-save-btn"
              disabled={savingRouting || !formBuilderStore.routingMeta.name.trim() || !formBuilderStore.routingMeta.workspace_id || !formBuilderStore.routingMeta.item_type_id}
            >
              {savingRouting ? t('common.saving') : t('forms.routing.save', 'Save routing')}
            </Button>

            <hr style="border-color: var(--ds-border);" />

            <h4 class="text-sm font-medium" style="color: var(--ds-text);">{t('forms.settings.title')}</h4>
            <DescriptionText>
              {t('migratedCopy.formBuilder.theseSettingsApplyOnlyToThisFormBrandingAndThePublicUrlAreChannelSetti')}
            </DescriptionText>

            <Checkbox
              id="form-require-auth"
              bind:checked={formBuilderStore.formConfig.require_auth}
              label={t('forms.settings.requireAuth')}
              hint="Only signed-in Windshift users can submit this form."
            />

            <Checkbox
              id="form-allow-attachments"
              dataTestid="form-allow-attachments"
              bind:checked={formBuilderStore.formConfig.allow_attachments}
              label={t('forms.settings.allowAttachments')}
            />

            <div>
              <TextField
                label={t('forms.settings.submitButton')}
                labelColor="default"
                placeholder={t('common.submit')}
                bind:value={formBuilderStore.formConfig.submit_button_text}
              />
            </div>

            <div>
              <TextField
                label={t('forms.settings.successMessage')}
                labelColor="default"
                placeholder={t('forms.settings.successMessagePlaceholder')}
                bind:value={formBuilderStore.formConfig.success_message}
              />
              <DescriptionText>{t('migratedCopy.formBuilder.shownAfterAResponseIsAccepted')}</DescriptionText>
            </div>

            <div>
              <TextField
                label={t('forms.settings.redirectUrl')}
                labelColor="default"
                placeholder="https://example.com/thank-you"
                bind:value={formBuilderStore.formConfig.redirect_url}
              />
              <DescriptionText>{t('migratedCopy.formBuilder.optionalHttpsDestinationOpenedAfterASuccessfulResponse')}</DescriptionText>
            </div>

            <Button onclick={() => showSettings = false} variant="default" size="small">
              {t('forms.builder.backToFields')}
            </Button>
        </div>
      </div>
    {:else}
      <FormDesigner
        controller={formBuilderStore}
        bind:titleDefault={formBuilderStore.routingMeta.title_template}
      />
    {/if}
  {:else}
    <!-- Form List -->
    <div class="flex-1 overflow-y-auto p-6">
      {#if formBuilderStore.forms.length === 0}
        <EmptyState
          icon={IconForms}
          title={t('forms.builder.noForms')}
          description={t('forms.builder.addFormHint')}
        >
          {#snippet action()}
            {#if onCreateForm}
              <!-- shortcut-guard-exempt: This is the page's single primary action. -->
              <Button onclick={onCreateForm} variant="primary" size="small" icon={IconPlus} dataTestid="form-create-open">
                {t('forms.createForm')}
              </Button>
            {/if}
          {/snippet}
        </EmptyState>
      {:else}
        <div class="space-y-2 max-w-2xl mx-auto">
          {#if onCreateForm}
            <div class="flex justify-end mb-2">
              <!-- shortcut-guard-exempt: This is the page's single primary action. -->
              <Button onclick={onCreateForm} variant="primary" size="small" icon={IconPlus} dataTestid="form-create-open">
                {t('forms.createForm')}
              </Button>
            </div>
          {/if}
          {#each formBuilderStore.forms as form}
            <div
              role="button"
              tabindex="0"
              data-testid={`form-row-${form.id}`}
              onclick={() => formBuilderStore.startEditFields(form)}
              onkeydown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); formBuilderStore.startEditFields(form); } }}
              class="group w-full flex items-center gap-4 p-4 rounded-lg border transition-colors hover:bg-[var(--ds-background-neutral-hovered)] cursor-pointer"
              style="border-color: var(--ds-border);"
            >
              <div class="w-10 h-10 rounded-lg flex items-center justify-center" style="background-color: {form.color}20;">
                <IconForms class="w-5 h-5" style="color: {form.color};" />
              </div>
              <div class="flex-1 text-left">
                <div class="text-sm" style="color: var(--ds-text);">{form.name}</div>
                {#if form.description}
                  <div class="text-xs mt-0.5" style="color: var(--ds-text-subtle);">{form.description}</div>
                {/if}
              </div>
              <span class="text-xs" style="color: var(--ds-text-subtle);">{t('forms.builder.editFields')}</span>
              <Button
                onclick={(e) => handleDeleteForm(form, e)}
                variant="ghost"
                size="small"
                icon={IconTrash}
                title={t('forms.deleteForm')}
                class="opacity-0 group-hover:opacity-100 group-focus-within:opacity-100 pointer-coarse:opacity-100 !text-[var(--ds-text-danger)]"
              />
            </div>
          {/each}
        </div>
      {/if}
    </div>
  {/if}
</div>

<FormPreviewModal
  bind:isOpen={showPreview}
  form={formBuilderStore.editingForm}
  fields={formBuilderStore.formFields.filter((field) => !field.is_hidden)}
  customFieldDefinitions={previewCustomFieldDefinitions}
  formConfig={formBuilderStore.formConfig}
  brandColor={channelBrandColor}
  onClose={() => showPreview = false}
/>
