<script>
  import Tags from '@lucide/svelte/icons/tags';
  import { labelCatalog } from '../api/configuration.js';
  import ColorDot from '../components/ColorDot.svelte';
  import Input from '../components/Input.svelte';
  import IconSelector from '../pickers/IconSelector.svelte';
  import { t } from '../stores/i18n.svelte.js';
  import { errorToast } from '../stores/toasts.svelte.js';
  import EntityManagerPage from './EntityManagerPage.svelte';

  let form = $state({ name: '', color: '#3b82f6' });
  let original = $state(null);
  const changes = $derived({
    ...(form.name !== original?.name && { name: form.name }),
    ...(form.color !== original?.color && { color: form.color }),
  });

  const columns = [
    { key: 'name', label: t('common.name'), slot: 'name', sortable: true },
    { key: 'color', label: t('common.color'), slot: 'color' },
    {
      key: 'item_count',
      label: t('settings.labels.usage'),
      sortable: true,
      render: (label) => String(label.item_count),
    },
    {
      key: 'actions',
      label: t('common.actions'),
      slot: 'actions',
      align: 'text-right',
      width: 'w-32',
    },
  ];

  function openCreate() {
    original = null;
    form = { name: '', color: '#3b82f6' };
  }

  function openEdit(label) {
    original = label;
    form = { name: label.name, color: label.color };
  }

  function confirmDeleteMessage(label) {
    return label.item_count > 0
      ? t('settings.labels.confirmDeleteInUse', { name: label.name, count: label.item_count })
      : t('settings.labels.confirmDelete', { name: label.name });
  }

  function handleError(err, phase) {
    if (phase !== 'save' || err?.status !== 409) return false;
    errorToast(t('settings.labels.alreadyExists', { name: form.name.trim() }));
    return true;
  }
</script>

<EntityManagerPage
  icon={Tags}
  title={t('common.labels')}
  subtitle={t('settings.labels.subtitle')}
  addLabel={t('settings.labels.addLabel')}
  addTestid="label-add"
  hotkeyScope="labels"
  actionTestidPrefix="label"
  emptyMessage={t('settings.labels.empty')}
  emptyIcon={Tags}
  searchText={(label) => label.name}
  searchPlaceholder={t('settings.labels.searchPlaceholder')}
  searchTestid="label-search"
  {columns}
  load={labelCatalog.getAll}
  create={() => labelCatalog.create(form)}
  update={(id) => labelCatalog.update(id, changes)}
  remove={(label) => labelCatalog.delete(label.id)}
  onOpenCreate={openCreate}
  onOpenEdit={openEdit}
  {confirmDeleteMessage}
  rowTestid={(label) => `label-row-${label.id}`}
  createTitle={t('settings.labels.addLabel')}
  editTitle={t('settings.labels.editLabel')}
  submitDisabled={() => !form.name.trim() || Object.keys(changes).length === 0}
  onError={handleError}
  cellSnippets={{ name: labelNameCell, color: labelColorCell }}
  formFields={labelFields}
>
</EntityManagerPage>

{#snippet labelNameCell(label)}
  <span style="color: var(--ds-text);">{label.name}</span>
{/snippet}

{#snippet labelColorCell(label)}
  <div class="flex items-center gap-2">
    <ColorDot color={label.color} class="w-4 h-4 border border-[var(--ds-border)]" />
    <span class="text-sm font-mono" style="color: var(--ds-text-subtle);">{label.color}</span>
  </div>
{/snippet}

{#snippet labelFields()}
  <div class="form-group">
    <label for="label-name">{t('common.name')}</label>
    <Input
      type="text"
      id="label-name"
      placeholder={t('settings.labels.namePlaceholder')}
      maxlength={100}
      bind:value={form.name}
      required
    />
  </div>

  <IconSelector
    bind:selectedColor={form.color}
    label={t('common.color')}
    colorOnly
    compact
    dataTestid="label-color"
  />
{/snippet}
