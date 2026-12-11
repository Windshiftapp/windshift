<script>
  import Group from '@lucide/svelte/icons/group';
  import DropdownMenu from '../../layout/DropdownMenu.svelte';
  import { t } from '../../stores/i18n.svelte.js';

  let {
    options = [],
    value = '',
    onchange,
  } = $props();

  let selected = $derived(options.find((option) => option.value === value) ?? null);

  let items = $derived([
    {
      id: 'none',
      title: t('collections.noGrouping'),
      selected: !selected,
      testid: 'list-group-by-none',
      onClick: () => onchange?.(null),
    },
    { type: 'divider' },
    ...options.map((option) => ({
      id: option.value,
      title: option.label,
      selected: option.value === value,
      testid: option.testId,
      onClick: () => onchange?.(option.field),
    })),
  ]);
</script>

<DropdownMenu
  triggerIcon={Group}
  triggerText={selected ? selected.label : t('collections.groupBy')}
  triggerLabel={t('collections.groupBy')}
  triggerTooltip={t('collections.groupBy')}
  triggerTestid="list-group-selector"
  triggerActive={Boolean(selected)}
  triggerClass="rounded-lg px-3 py-1.5 text-sm text-[var(--ds-text)] bg-[var(--ctx-surface,var(--ds-background-neutral))] hover:bg-[var(--ctx-hover-bg,var(--ds-surface-hovered))]"
  placement="bottom-start"
  maxWidth="max-w-xs"
  {items}
/>
