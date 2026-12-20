<script>
  import IconSearch from '@tabler/icons-svelte-runes/icons/search';
  import IconPlus from '@tabler/icons-svelte-runes/icons/plus';
  import IconTextSize from '@tabler/icons-svelte-runes/icons/text-size';
  import IconForms from '@tabler/icons-svelte-runes/icons/forms';
  import IconCheckbox from '@tabler/icons-svelte-runes/icons/checkbox';
  import IconSelect from '@tabler/icons-svelte-runes/icons/select';
  import IconAlignBoxLeftTop from '@tabler/icons-svelte-runes/icons/align-box-left-top';
  import { t } from '../../stores/i18n.svelte.js';
  import Input from '../../components/Input.svelte';

  let {
    fields = [],
    formFields = [],
    searchQuery = $bindable(''),
    onAdd = () => {},
  } = $props();

  function getFieldIcon(field) {
    if (field.type === 'virtual') {
      if (field.fieldType === 'textarea') return IconAlignBoxLeftTop;
      if (field.fieldType === 'select' || field.fieldType === 'cascading_select') return IconSelect;
      if (field.fieldType === 'checkbox') return IconCheckbox;
      return IconTextSize;
    }
    if (field.type === 'default') return IconForms;
    return IconTextSize;
  }

  function isAdded(field) {
    return formFields.some(
      (configured) =>
        configured.field_type === field.type && configured.field_identifier === field.identifier
    );
  }

  // Group fields by category
  let groupedFields = $derived(() => {
    const groups = {};
    for (const field of fields) {
      const cat = field.category || 'Other';
      if (!groups[cat]) groups[cat] = [];
      groups[cat].push(field);
    }
    return groups;
  });
</script>

<div class="w-72 border-l border-ds-border overflow-y-auto bg-ds-surface-raised">
  <div class="p-4">
    <h4 class="text-sm font-medium mb-3 text-ds-text">{t('forms.builder.availableFields')}</h4>

    <!-- Search -->
    <div class="relative mb-3">
      <IconSearch class="absolute left-3 top-1/2 -translate-y-1/2 w-4 h-4 text-ds-text-disabled" />
      <Input
        type="text"
        bind:value={searchQuery}
        placeholder={t('forms.builder.searchFields')}
        class="w-full pl-9 pr-3 py-2 text-sm rounded-lg border border-ds-border bg-ds-surface text-ds-text"
      />
    </div>

    <!-- Field Groups -->
    {#each Object.entries(groupedFields()) as [category, categoryFields]}
      <div class="mb-4">
        <h5 class="text-xs font-medium uppercase tracking-wider mb-2 text-ds-text-subtle">
          {category}
        </h5>
        <div class="space-y-1">
          {#each categoryFields as field}
            {@const FieldIcon = getFieldIcon(field)}
            {@const added = isAdded(field)}
            <div
              data-available-field={JSON.stringify(field)}
              class="flex items-center gap-2 px-3 py-2 rounded-lg text-sm transition-colors text-ds-text {added ? 'opacity-40 cursor-not-allowed' : 'cursor-grab hover:bg-[var(--ds-background-neutral-hovered)]'}"
            >
              <FieldIcon class="w-4 h-4 flex-shrink-0 text-ds-text-subtle" />
              <span class="flex-1 truncate">{field.name}</span>
              {#if !added}
                <button
                  onclick={() => onAdd(field)}
                  class="p-0.5 rounded hover:bg-[var(--ds-background-neutral-hovered)]"
                  title={t('forms.builder.addField')}
                >
                  <IconPlus class="w-3.5 h-3.5 text-ds-text-subtle" />
                </button>
              {/if}
            </div>
          {/each}
        </div>
      </div>
    {/each}

    {#if fields.length === 0}
      <p class="text-xs text-center py-4 text-ds-text-subtle">
        {t('forms.builder.noFieldsAvailable')}
      </p>
    {/if}
  </div>
</div>
