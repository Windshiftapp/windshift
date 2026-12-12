<script>
  import { untrack } from 'svelte';
  import { BasePicker } from '.';
  import { t } from '../stores/i18n.svelte.js';
  import { errorToast } from '../stores/toasts.svelte.js';
  import { parseLabelValue, labelIdsForNames } from './labelComboboxUtils.js';
  import LabelCreateRow from './LabelCreateRow.svelte';
  import LabelItemRow from './LabelItemRow.svelte';

  let {
    id = undefined,
    testidPrefix = null,
    value = $bindable(/** @type {string[] | string} */ ([])),
    placeholder = '',
    class: className = '',
    disabled = false,
    labels: providedLabels = null,
    loading: providedLoading = false,
    loadKey = 'default',
    loadLabels,
    createLabel,
    onOpen = null,
    onClose = null,
    onSelect = () => {},
    onCancel = () => {},
  } = $props();

  const resolvedPlaceholder = $derived(placeholder || t('pickers.selectLabels'));
  let loadedLabels = $state([]);
  let createdLabels = $state([]);
  let internalLoading = $state(false);
  let error = $state(null);
  let loadToken = 0;

  const labels = $derived([...(providedLabels ?? loadedLabels), ...createdLabels]);
  const loading = $derived(providedLabels === null ? internalLoading : providedLoading);
  const valueAsNames = $derived.by(() => parseLabelValue(value));
  const valueAsIds = $derived.by(() => labelIdsForNames(valueAsNames, labels));

  $effect(() => {
    loadKey;
    if (providedLabels !== null || !loadLabels) return;
    untrack(() => void refreshLabels());
  });

  async function refreshLabels() {
    const token = ++loadToken;
    internalLoading = true;
    error = null;
    createdLabels = [];
    try {
      const response = await loadLabels();
      if (token === loadToken) loadedLabels = response || [];
    } catch (loadError) {
      if (token !== loadToken) return;
      console.error('Failed to load labels:', loadError);
      error = loadError.message || 'Failed to load labels';
      loadedLabels = [];
    } finally {
      if (token === loadToken) internalLoading = false;
    }
  }

  function handleChange(selectedIds = []) {
    const selectedLabels = selectedIds
      .map((selectedId) => labels.find((label) => label.id === selectedId))
      .filter(Boolean);
    value = selectedLabels.map((label) => label.name);
    onSelect({ value, labels: selectedLabels });
  }

  function findLabelByName(name) {
    const key = name.toLowerCase();
    return labels.find((label) => label.name?.toLowerCase() === key);
  }

  async function createLabelNamed(name) {
    try {
      const newLabel = await createLabel(name);
      if (newLabel) createdLabels = [...createdLabels, newLabel];
      return newLabel ?? null;
    } catch (createError) {
      console.error('Failed to create label:', createError);
      errorToast(t('dialogs.alerts.failedToCreateLabel', { error: createError.message }));
      return null;
    }
  }

  async function handleCreate(searchQuery) {
    if (!createLabel) return false;
    const names = parseLabelValue(searchQuery).filter(
      (name, index, all) => all.findIndex((other) => other.toLowerCase() === name.toLowerCase()) === index
    );
    if (names.length === 0) return false;

    const selectedNames = [...valueAsNames];
    let allResolved = true;
    for (const name of names) {
      const label = findLabelByName(name) ?? (await createLabelNamed(name));
      if (!label) {
        allResolved = false;
      } else if (!selectedNames.includes(label.name)) {
        selectedNames.push(label.name);
      }
    }

    const selected = selectedNames
      .map((labelName) => labels.find((label) => label.name === labelName))
      .filter(Boolean);
    value = selected.map((label) => label.name);
    onSelect({ value, labels: selected });
    return allResolved;
  }
</script>

<BasePicker
  {id}
  value={valueAsIds}
  items={labels}
  {loading}
  {error}
  placeholder={resolvedPlaceholder}
  {disabled}
  class={className}
  multiple
  allowCreate
  onCreate={handleCreate}
  separatorKeys={[',']}
  searchFields={['name']}
  getValue={(label) => label?.id}
  getLabel={(label) => label?.name ?? ''}
  optionTestid={testidPrefix ? (option) => `${testidPrefix}-option-${option.value}` : null}
  onOpen={() => onOpen?.()}
  onClose={() => onClose?.()}
  onChange={handleChange}
  onCancel={() => onCancel?.()}
>
  {#snippet itemSnippet({ item: label })}
    <LabelItemRow {label} />
  {/snippet}

  {#snippet noResultsSnippet({ searchQuery, onCreate })}
    <LabelCreateRow
      {searchQuery}
      oncreate={onCreate}
      testid={testidPrefix ? `${testidPrefix}-create` : 'label-picker-create'}
    />
  {/snippet}
</BasePicker>
