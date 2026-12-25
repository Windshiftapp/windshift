<script>
  import { sla } from '../api/sla.js';
  import Button from '../components/Button.svelte';
  import DataTable from '../components/DataTable.svelte';
  import Lozenge from '../components/Lozenge.svelte';
  import Modal from '../dialogs/Modal.svelte';
  import ModalHeader from '../dialogs/ModalHeader.svelte';
  import WorkingCalendarEditor from '../features/sla/WorkingCalendarEditor.svelte';
  import Clock from '@lucide/svelte/icons/clock';
  import Plus from '@lucide/svelte/icons/plus';
  import { t } from '../stores/i18n.svelte.js';
  import { errorToast } from '../stores/toasts.svelte.js';
  import { toHotkeyString } from '../utils/keyboardShortcuts.js';
  import {
    CalendarTabState,
    calendarDeleteAction,
    calendarEditAction,
    calendarImpactAction,
  } from '../features/sla/calendarTabState.svelte.js';

  let { team, canEdit = false } = $props();

  const calendarState = new CalendarTabState({
    api: {
      load: () => sla.getTeamCalendars(team.id),
      create: (payload) => sla.createTeamCalendar(team.id, payload),
      update: (id, payload) => sla.updateTeamCalendar(team.id, id, payload),
      remove: (id) => sla.deleteTeamCalendar(team.id, id),
    },
    messages: {
      loadFailed: 'teams.serviceHours.loadFailed',
      updated: 'teams.serviceHours.updated',
      created: 'teams.serviceHours.created',
      deleted: 'teams.serviceHours.deleted',
      deleteTitle: 'teams.serviceHours.deleteCalendar',
      deleteConfirm: 'teams.serviceHours.deleteConfirm',
      deleteBlocked: 'teams.serviceHours.deleteBlocked',
    },
  });

  let impact = $state(null);
  let impactLoading = $state(false);

  $effect(() => {
    if (!team?.id) return;
    void calendarState.loadCalendars();
  });

  async function previewImpact(calendar) {
    impact = { calendar, workspaces: [] };
    impactLoading = true;
    try {
      impact = { calendar, ...(await sla.getTeamCalendarImpact(team.id, calendar.id)) };
    } catch (err) {
      errorToast(err?.message || t('teams.serviceHours.impactFailed'));
      impact = null;
    } finally {
      impactLoading = false;
    }
  }

  const columns = $derived([
    { key: 'name', label: t('common.name') },
    { key: 'timezone', label: t('teams.serviceHours.timezone') },
    { key: 'is_default', label: t('common.default'), width: '100px', slot: 'is_default' },
    { key: 'actions', label: t('common.actions') },
  ]);

  function buildActions(calendar) {
    if (!canEdit) return [];
    return [
      calendarImpactAction(calendar, () => previewImpact(calendar), 'team-calendar'),
      calendarEditAction(calendar, () => calendarState.startEdit(calendar), 'team-calendar'),
      calendarDeleteAction(calendar, () => calendarState.remove(calendar), 'team-calendar'),
    ];
  }
</script>

<div class="space-y-4" data-testid="team-service-hours">
  <div class="flex items-center justify-between">
    <div>
      <h3 class="text-base font-medium" style="color: var(--ds-text)">
        {t('teams.serviceHours.title')}
      </h3>
      <p class="text-sm" style="color: var(--ds-text-subtle)">
        {t('teams.serviceHours.subtitle')}
      </p>
    </div>
    {#if canEdit}
      <Button
        variant="primary"
        icon={Plus}
        onclick={calendarState.startCreate}
        dataTestid="team-calendar-add"
        keyboardHint="A"
        hotkeyConfig={{ key: toHotkeyString('serviceLevels', 'add'), guard: () => !calendarState.showEditor }}
      >
        {t('teams.serviceHours.createCalendar')}
      </Button>
    {/if}
  </div>

  {#if calendarState.error}
    <div class="text-sm" style="color: var(--ds-text-danger)" data-testid="team-service-hours-error">
      {calendarState.error}
    </div>
  {/if}

  <DataTable
    columns={columns}
    data={calendarState.calendars}
    keyField="id"
    loading={calendarState.loading}
    emptyMessage={t('teams.serviceHours.noCalendars')}
    emptyIcon={Clock}
    actionItems={buildActions}
    actionTriggerTestid={(calendar) => `team-calendar-actions-${calendar.id}`}
    rowAttrs={(calendar) => ({ 'data-testid': `team-calendar-row-${calendar.id}` })}
  >
    {#snippet is_default(calendar)}
      {#if calendar.is_default}
        <Lozenge color="green" text={t('common.default')} />
      {/if}
    {/snippet}
  </DataTable>
</div>

<WorkingCalendarEditor
  bind:isOpen={calendarState.showEditor}
  calendar={calendarState.editing}
  onSave={calendarState.save}
  onClose={() => {
    calendarState.closeEditor();
  }}
/>

<Modal
  isOpen={impact !== null}
  onclose={() => (impact = null)}
  maxWidth="max-w-2xl"
  dataTestid="team-calendar-impact-dialog"
>
  {#snippet children()}
    <ModalHeader title={t('teams.serviceHours.impactTitle', { name: impact?.calendar?.name ?? '' })} showCloseButton={false} />
    <div class="px-6 py-4 max-h-[60vh] overflow-y-auto">
      {#if impactLoading}
        <div style="color: var(--ds-text-subtle)">{t('common.loading')}</div>
      {:else if !impact?.workspaces?.length}
        <div style="color: var(--ds-text-subtle)">{t('teams.serviceHours.noImpact')}</div>
      {:else}
        {#each impact.workspaces as workspace (workspace.workspace_id)}
          <div class="mb-4 rounded border p-3" style="border-color: var(--ds-border)">
            <div data-testid="team-calendar-impact-workspace-{workspace.workspace_id}">
              {workspace.workspace_name}
            </div>
            <div class="text-xs mt-1" style="color: var(--ds-text-subtle)">
              {t('teams.serviceHours.impactCycles', { count: workspace.ongoing_cycles })}
            </div>
            {#if workspace.goal_targets?.length}
              <ul class="mt-2 text-sm list-disc list-inside">
                {#each workspace.goal_targets as target (target.target_id)}
                  <li>{target.metric_name} · {target.target_ms} ms</li>
                {/each}
              </ul>
            {/if}
          </div>
        {/each}
      {/if}
    </div>
    <div class="px-6 py-4 border-t flex justify-end" style="border-color: var(--ds-border)">
      <Button variant="default" onclick={() => (impact = null)}>{t('common.close')}</Button>
    </div>
  {/snippet}
</Modal>
