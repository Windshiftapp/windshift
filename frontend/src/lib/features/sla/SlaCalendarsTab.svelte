<script>
  import { sla } from '../../api/sla.js';
  import PageHeader from '../../layout/PageHeader.svelte';
  import Button from '../../components/Button.svelte';
  import DataTable from '../../components/DataTable.svelte';
  import Lozenge from '../../components/Lozenge.svelte';
  import WorkingCalendarEditor from './WorkingCalendarEditor.svelte';
  import Calendar from '@lucide/svelte/icons/calendar';
  import Plus from '@lucide/svelte/icons/plus';
  import { t } from '../../stores/i18n.svelte.js';
  import { toHotkeyString } from '../../utils/keyboardShortcuts.js';
  import {
    CalendarTabState,
    calendarDeleteAction,
    calendarEditAction,
  } from './calendarTabState.svelte.js';

  let { workspaceId = null } = $props();

  const calendarState = new CalendarTabState({
    api: {
      load: () => sla.getAvailableCalendars(workspaceId),
      create: (payload) => sla.createCalendar(workspaceId, payload),
      update: (id, payload) => sla.updateCalendar(workspaceId, id, payload),
      remove: (id) => sla.deleteCalendar(workspaceId, id),
    },
    messages: {
      loadFailed: 'workspaceSettings.serviceLevels.loadFailed',
      updated: 'workspaceSettings.serviceLevels.calendarUpdated',
      created: 'workspaceSettings.serviceLevels.calendarCreated',
      deleted: 'workspaceSettings.serviceLevels.calendarDeleted',
      deleteTitle: 'workspaceSettings.serviceLevels.deleteCalendar',
      deleteConfirm: 'workspaceSettings.serviceLevels.deleteCalendarConfirm',
      deleteBlocked: 'workspaceSettings.serviceLevels.deleteCalendarBlocked',
    },
  });

  // WorkspaceSettings keeps one component mounted across /settings/* routes,
  // so follow the prop instead of loading once on mount.
  let loadedWorkspaceId = null;
  $effect(() => {
    if (!workspaceId || workspaceId === loadedWorkspaceId) return;
    loadedWorkspaceId = workspaceId;
    void calendarState.loadCalendars();
  });

  const columns = $derived([
    { key: 'name', label: t('common.name') },
    { key: 'timezone', label: t('workspaceSettings.serviceLevels.timezone') },
    { key: 'owner', label: t('workspaceSettings.serviceLevels.owner'), width: '140px', slot: 'owner' },
    { key: 'is_default', label: t('common.default'), width: '100px', slot: 'is_default' },
    { key: 'actions', label: t('common.actions') },
  ]);

  function ownerLabel(calendar) {
    return calendar.team_id
      ? calendar.team_name || t('workspaceSettings.serviceLevels.sharedByTeam')
      : t('workspaceSettings.serviceLevels.ownedByWorkspace');
  }

  function buildActions(calendar) {
    // Team-owned calendars are managed by the team's admins elsewhere.
    if (calendar.team_id) return [];
    return [
      calendarEditAction(calendar, () => calendarState.startEdit(calendar), 'sla-calendar'),
      calendarDeleteAction(calendar, () => calendarState.remove(calendar), 'sla-calendar'),
    ];
  }
</script>

<PageHeader
  icon={Calendar}
  title={t('workspaceSettings.serviceLevels.calendarsTitle')}
  subtitle={t('workspaceSettings.serviceLevels.calendarsSubtitle')}
>
  {#snippet actions()}
    <Button
      variant="primary"
      icon={Plus}
      onclick={calendarState.startCreate}
      disabled={calendarState.loading}
      dataTestid="sla-calendar-add"
      keyboardHint="A"
      hotkeyConfig={{ key: toHotkeyString('serviceLevels', 'add'), guard: () => !calendarState.showEditor }}
    >
      {t('workspaceSettings.serviceLevels.createCalendar')}
    </Button>
  {/snippet}
</PageHeader>

{#if calendarState.error}
  <div class="mb-3 text-sm" style="color: var(--ds-text-danger)" data-testid="sla-calendars-error">
    {calendarState.error}
  </div>
{/if}

<DataTable
  columns={columns}
  data={calendarState.calendars}
  keyField="id"
  loading={calendarState.loading}
  emptyMessage={t('workspaceSettings.serviceLevels.noCalendars')}
  emptyIcon={Calendar}
  actionItems={buildActions}
  actionTriggerTestid={(calendar) => `sla-calendar-actions-${calendar.id}`}
  rowAttrs={(calendar) => ({ 'data-testid': `sla-calendar-row-${calendar.id}` })}
>
  {#snippet owner(calendar)}
    <span class="text-xs" style="color: var(--ds-text-subtle)">{ownerLabel(calendar)}</span>
  {/snippet}
  {#snippet is_default(calendar)}
    {#if calendar.is_default}
      <Lozenge color="green" text={t('common.default')} />
    {/if}
  {/snippet}
</DataTable>

<WorkingCalendarEditor
  bind:isOpen={calendarState.showEditor}
  calendar={calendarState.editing}
  {workspaceId}
  onSave={calendarState.save}
  onClose={() => {
    calendarState.closeEditor();
  }}
/>
