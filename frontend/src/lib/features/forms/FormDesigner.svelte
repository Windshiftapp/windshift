<script>
  import { onDestroy } from 'svelte';
  import { draggable, dropTargetForElements } from '@atlaskit/pragmatic-drag-and-drop/element/adapter';
  import { attachClosestEdge, extractClosestEdge } from '@atlaskit/pragmatic-drag-and-drop-hitbox/closest-edge';
  import IconGripVertical from '@tabler/icons-svelte-runes/icons/grip-vertical';
  import IconTrash from '@tabler/icons-svelte-runes/icons/trash';
  import IconAsterisk from '@tabler/icons-svelte-runes/icons/asterisk';
  import IconPlus from '@tabler/icons-svelte-runes/icons/plus';
  import IconTextSize from '@tabler/icons-svelte-runes/icons/text-size';
  import IconForms from '@tabler/icons-svelte-runes/icons/forms';
  import IconCheckbox from '@tabler/icons-svelte-runes/icons/checkbox';
  import IconSelect from '@tabler/icons-svelte-runes/icons/select';
  import IconAlignBoxLeftTop from '@tabler/icons-svelte-runes/icons/align-box-left-top';
  import IconPencil from '@tabler/icons-svelte-runes/icons/pencil';
  import { t } from '../../stores/i18n.svelte.js';
  import TextField from '../../components/TextField.svelte';
  import Textarea from '../../components/Textarea.svelte';
  import Input from '../../components/Input.svelte';
  import Label from '../../components/Label.svelte';
  import FormField from '../../components/FormField.svelte';
  import Checkbox from '../../components/Checkbox.svelte';
  import FormFieldPalette from './FormFieldPalette.svelte';

  let {
    controller,
    titleDefault = $bindable(''),
  } = $props();

  let root = $state(null);
  let setupCleanups = [];
  let expandedFields = $state(new Set());

  function toggleFieldExpanded(fieldKey) {
    const next = new Set(expandedFields);
    if (next.has(fieldKey)) next.delete(fieldKey);
    else next.add(fieldKey);
    expandedFields = next;
  }

  onDestroy(() => {
    setupCleanups.forEach((fn) => fn());
    setupCleanups = [];
  });

  function setupDragAndDrop() {
    if (!root) return;
    setupCleanups.forEach((fn) => fn());
    setupCleanups = [];

    /** @type {NodeListOf<HTMLElement>} */ (root.querySelectorAll('[data-available-field]')).forEach((element) => {
      const fieldDataStr = element.dataset.availableField;
      if (!fieldDataStr) return;
      const fieldData = JSON.parse(fieldDataStr);
      const cleanup = draggable({
        element,
        getInitialData: () => ({ field: fieldData, type: 'available-field' }),
        onDragStart: () => { element.style.opacity = '0.5'; },
        onDrop: () => { element.style.opacity = ''; }
      });
      setupCleanups.push(cleanup);
    });

    /** @type {NodeListOf<HTMLElement>} */ (root.querySelectorAll('[data-form-field]')).forEach((element) => {
      const fieldIndex = parseInt(element.dataset.fieldIndex);
      const fieldId = element.dataset.formField;

      const dragCleanup = draggable({
        element,
        getInitialData: () => ({ fieldIndex, type: 'form-field' }),
        onDragStart: () => {
          element.style.opacity = '0.5';
          controller.setDraggedField(fieldId);
        },
        onDrop: () => {
          element.style.opacity = '';
          controller.clearDraggedField();
        }
      });
      setupCleanups.push(dragCleanup);

      const dropCleanup = dropTargetForElements({
        element,
        canDrop: ({ source }) => {
          const data = source.data;
          if (data.type === 'form-field' && data.fieldIndex === fieldIndex) return false;
          return data.type === 'available-field' || data.type === 'form-field';
        },
        getData: ({ input, element: el }) => {
          return attachClosestEdge({}, { input, element: el, allowedEdges: ['top', 'bottom'] });
        },
        onDragEnter: ({ self }) => {
          const closestEdge = extractClosestEdge(self.data);
          controller.setDragState(fieldId, { closestEdge });
        },
        onDragLeave: () => {
          controller.setDragState(fieldId, { closestEdge: null });
        },
        onDrop: ({ self, source }) => {
          const closestEdge = extractClosestEdge(self.data);
          const data = source.data;

          if (data.type === 'available-field') {
            controller.addFieldAtPosition(data.field, fieldIndex, closestEdge);
          } else if (data.type === 'form-field') {
            controller.reorderField(data.fieldIndex, fieldIndex, closestEdge);
          }

          controller.clearDragState();
        }
      });
      setupCleanups.push(dropCleanup);
    });

    const emptyDropZone = /** @type {HTMLElement | null} */ (root.querySelector('[data-form-drop-zone]'));
    if (emptyDropZone) {
      const dropCleanup = dropTargetForElements({
        element: emptyDropZone,
        canDrop: ({ source }) => source.data.type === 'available-field',
        onDrop: ({ source }) => {
          controller.addField(source.data.field);
          controller.clearDragState();
        }
      });
      setupCleanups.push(dropCleanup);
    }
  }

  $effect(() => {
    if (controller.formFields && controller.fieldSearchQuery !== undefined) {
      void controller.formFields.length;
      void controller.fieldSearchQuery;
      queueMicrotask(() => setupDragAndDrop());
    }
  });

  function getFieldTypeIcon(field) {
    if (field.field_type === 'virtual') {
      const type = field.virtual_field_type;
      if (type === 'textarea') return IconAlignBoxLeftTop;
      if (type === 'select' || type === 'cascading_select') return IconSelect;
      if (type === 'checkbox') return IconCheckbox;
      return IconTextSize;
    }
    if (field.field_type === 'default') return IconForms;
    return IconTextSize;
  }

  function getFieldTypeBadge(field) {
    if (field.field_type === 'default') return 'Default';
    if (field.field_type === 'custom') return 'Custom';
    if (field.field_type === 'virtual') return field.virtual_field_type || 'Virtual';
    return field.field_type;
  }

  function parseOptionsJson(json) {
    if (!json) return [];
    try {
      const parsed = JSON.parse(json);
      return Array.isArray(parsed) ? parsed : [];
    } catch {
      return [];
    }
  }

  function writeOptions(fieldIdx, options) {
    controller.updateFieldProperty(fieldIdx, 'virtual_field_options', JSON.stringify(options));
  }

  function addOption(fieldIdx) {
    const opts = parseOptionsJson(controller.formFields[fieldIdx].virtual_field_options);
    opts.push({ value: '', label: '' });
    writeOptions(fieldIdx, opts);
  }

  function removeOption(fieldIdx, optIdx) {
    const opts = parseOptionsJson(controller.formFields[fieldIdx].virtual_field_options);
    opts.splice(optIdx, 1);
    writeOptions(fieldIdx, opts);
  }

  function updateOptionLabel(fieldIdx, optIdx, value) {
    const opts = parseOptionsJson(controller.formFields[fieldIdx].virtual_field_options);
    const prev = opts[optIdx] || { value: '', label: '' };
    const autoSync = !prev.value || prev.value === prev.label;
    opts[optIdx] = { value: autoSync ? value : prev.value, label: value };
    writeOptions(fieldIdx, opts);
  }

  function updateOptionValue(fieldIdx, optIdx, value) {
    const opts = parseOptionsJson(controller.formFields[fieldIdx].virtual_field_options);
    const prev = opts[optIdx] || { value: '', label: '' };
    opts[optIdx] = { ...prev, value };
    writeOptions(fieldIdx, opts);
  }

  function isTitleField(field) {
    return field.field_type === 'default' && field.field_identifier === 'title';
  }
</script>

<div class="flex-1 flex overflow-hidden" bind:this={root} data-testid="form-designer">
  <div class="flex-1 overflow-y-auto p-6">
    <div class="max-w-xl mx-auto">
      {#if controller.formFields.length === 0}
        <div
          data-form-drop-zone
          class="border-2 border-dashed border-ds-border rounded-lg p-12 text-center text-ds-text-subtle"
        >
          <IconForms class="w-12 h-12 mx-auto mb-3" />
          <p class="text-sm">{t('forms.builder.dropFieldsHere')}</p>
          <p class="text-xs mt-1">{t('forms.builder.dragFromPalette')}</p>
        </div>
      {:else}
        <div class="space-y-2" data-form-drop-zone>
          {#each controller.formFields as field, index}
            {@const dragState = controller.fieldDragState.get(field.field_identifier + '_' + index)}
            {@const isVirtualSelect = field.field_type === 'virtual' && field.virtual_field_type === 'select'}
            {@const fieldKey = field.field_identifier + '_' + index}
            {@const isExpanded = expandedFields.has(fieldKey)}
            {@const isTitle = isTitleField(field)}
            <div>
            <div
              data-form-field={field.field_identifier + '_' + index}
              data-field-index={index}
              class="group relative flex items-center gap-3 p-3 rounded-lg border border-ds-border bg-ds-surface transition-colors cursor-grab"
            >
              {#if dragState?.closestEdge === 'top'}
                <div class="absolute top-0 left-0 right-0 h-0.5 bg-[var(--ds-interactive)]" style="transform: translateY(-50%);"></div>
              {/if}
              {#if dragState?.closestEdge === 'bottom'}
                <div class="absolute bottom-0 left-0 right-0 h-0.5 bg-[var(--ds-interactive)]" style="transform: translateY(50%);"></div>
              {/if}

              <IconGripVertical class="w-4 h-4 flex-shrink-0 text-ds-text-disabled" />

              <div class="flex-1 min-w-0">
                <div class="flex items-center gap-2">
                  <span class="text-sm truncate text-ds-text">
                    {field.display_name || field.field_label || field.field_identifier}
                  </span>
                  <span class="px-1.5 py-0.5 text-[10px] rounded bg-ds-background-neutral text-ds-text-subtle">
                    {getFieldTypeBadge(field)}
                  </span>
                  {#if field.is_hidden}
                    <span
                      class="px-1.5 py-0.5 text-[10px] rounded bg-ds-background-neutral text-ds-text-subtle"
                      data-testid={`form-field-hidden-${index}`}
                    >
                      {t('forms.builder.hidden')}
                    </span>
                  {/if}
                </div>
                {#if field.description}
                  <p class="text-xs mt-0.5 truncate text-ds-text-subtle">{field.description}</p>
                {/if}
              </div>

              <button
                onclick={() => toggleFieldExpanded(fieldKey)}
                data-testid={`form-field-edit-${index}`}
                class="flex items-center gap-1 rounded px-2 py-1 text-xs transition-colors {isExpanded ? 'text-ds-interactive' : 'text-ds-text-disabled'}"
                title={t('migratedCopy.formDesigner.editLabelAndHelpText')}
              >
                <IconPencil class="w-4 h-4" />
                {t('common.edit')}
              </button>

              <button
                onclick={() => controller.toggleFieldRequired(index)}
                data-testid={`form-field-required-${index}`}
                disabled={isTitle && field.is_hidden}
                class="flex items-center gap-1 rounded px-2 py-1 text-xs transition-colors disabled:opacity-40 disabled:cursor-not-allowed {field.is_required ? 'text-ds-text-danger' : 'text-ds-text-disabled'}"
                title={field.is_required ? t('forms.builder.required') : t('forms.builder.optional')}
              >
                <IconAsterisk class="w-4 h-4" />
                {field.is_required ? t('forms.builder.required') : t('forms.builder.optional')}
              </button>

              <button
                onclick={() => controller.removeField(index)}
                data-testid={`form-field-remove-${index}`}
                disabled={isTitle}
                class="flex items-center gap-1 rounded px-2 py-1 text-xs text-ds-text-danger hover:bg-[var(--ds-background-danger-hovered)] disabled:opacity-40 disabled:cursor-not-allowed disabled:hover:bg-transparent"
                title={isTitle ? t('validation.requiredField', { field: t('requestForm.title') }) : t('common.remove')}
              >
                <IconTrash class="w-4 h-4" />
                {t('common.remove')}
              </button>
            </div>

            {#if isExpanded || isVirtualSelect}
              {@const options = parseOptionsJson(field.virtual_field_options)}
              <div class="mt-1 ml-7 pl-4 py-2 border-l-2 border-ds-border space-y-3">
                {#if isExpanded}
                  <TextField
                    label="Label"
                    labelColor="default"
                    labelClass="mb-1"
                    type="text"
                    value={field.display_name ?? ''}
                    oninput={(e) => controller.updateFieldProperty(index, 'display_name', e.currentTarget.value)}
                    placeholder={field.field_name || field.field_identifier}
                    size="small"
                  />
                  <div>
                    <FormField class="contents">
                    <Label color="default" class="mb-1">{t('migratedCopy.formDesigner.helpText')}</Label>
                    <Textarea
                      value={field.description ?? ''}
                      oninput={(e) => controller.updateFieldProperty(index, 'description', e.currentTarget.value)}
                      rows={2}
                      placeholder={t('migratedCopy.formDesigner.optionalInstructionsShownBelowTheField')}
                      size="small"
                    />
                    </FormField>
                  </div>

                  {#if isTitle}
                    <Checkbox
                      id={`form-field-title-hidden-${index}`}
                      dataTestid={`form-field-title-hidden-${index}`}
                      checked={field.is_hidden === true}
                      onchange={(checked) => controller.updateFieldProperty(index, 'is_hidden', checked)}
                      label={t('forms.builder.hidden')}
                      hint={t('forms.builder.hideTitleHint')}
                    />
                    <TextField
                      label={t('fields.defaultValue')}
                      labelColor="default"
                      labelClass="mb-1"
                      bind:value={titleDefault}
                      placeholder={'Request: {{type.name}} from {{requester.name}}'}
                      requiredMark={field.is_hidden === true}
                      helper={t('forms.builder.defaultValueHint')}
                      size="small"
                      dataTestid={`form-field-title-default-${index}`}
                    />
                  {/if}
                {/if}

                {#if isVirtualSelect}
                <div class="text-xs font-medium text-ds-text-subtle">{t('common.options')}</div>
                {#each options as opt, optIdx (optIdx)}
                  <div class="flex items-center gap-2">
                    <Input
                      type="text"
                      value={opt.label ?? ''}
                      oninput={(e) => updateOptionLabel(index, optIdx, e.currentTarget.value)}
                      placeholder={t('actions.preview.label')}
                      class="flex-1"
                      size="small"
                    />
                    <Input
                      type="text"
                      value={opt.value ?? ''}
                      oninput={(e) => updateOptionValue(index, optIdx, e.currentTarget.value)}
                      placeholder="value"
                      class="w-32"
                      size="small"
                    />
                    <button
                      onclick={() => removeOption(index, optIdx)}
                      class="p-1 rounded hover:bg-[var(--ds-background-danger-hovered)]"
                      title={t('common.remove')}
                    >
                      <IconTrash class="w-3.5 h-3.5 text-ds-text-danger" />
                    </button>
                  </div>
                {/each}
                <button
                  onclick={() => addOption(index)}
                  class="text-xs flex items-center gap-1 text-ds-interactive"
                >
                  <IconPlus class="w-3.5 h-3.5" /> {t('requestTypeFields.addOption')}
                </button>
                {/if}
              </div>
            {/if}
            </div>
          {/each}
        </div>
      {/if}
    </div>
  </div>

  <FormFieldPalette
    fields={controller.searchFilteredFields}
    formFields={controller.formFields}
    bind:searchQuery={controller.fieldSearchQuery}
    onAdd={(field) => controller.addField(field)}
  />
</div>
