<script>
  import { t } from '../../stores/i18n.svelte.js';
  import { onMount } from 'svelte';
  import ColorDot from '../../components/ColorDot.svelte';
  import { ai, llmProviders } from '../../api/ai.js';
  import { fetchAPI } from '../../api/core.js';
  import IconMessageChatbot from '@tabler/icons-svelte-runes/icons/message-chatbot';
  import CalendarPlus from '@lucide/svelte/icons/calendar-plus';
  import RotateCcw from '@lucide/svelte/icons/rotate-ccw';
  import CheckCircle from '@lucide/svelte/icons/check-circle';
  import AlertCircle from '@lucide/svelte/icons/alert-circle';
  import { authStore } from '../../stores/auth.svelte.js';
  import { profileToday } from '../../utils/dateFormatter.js';
  import { workspacePermissions } from '../../stores/workspacePermissions.svelte.js';
  import { navigate } from '../../router.js';
  import PageHeader from '../../layout/PageHeader.svelte';
  import Card from '../../components/Card.svelte';
  import Spinner from '../../components/Spinner.svelte';
  import Button from '../../components/Button.svelte';
  import Select from '../../components/Select.svelte';
  import DescriptionText from '../../components/DescriptionText.svelte';
  import ItemKey from '../../components/ItemKey.svelte';
  import { formatDurationMinutes } from '../../utils/timeUtils.js';

  let loading = $state(false);
  let scheduling = $state(false);
  let plan = $state(null);
  let error = $state('');
  let scheduled = $state(false);
  let scheduledOutcome = $state({ total: 0, skipped: 0 });
  let scheduleErrors = $state([]);
  let connections = $state([]);
  let selectedConnectionId = $state(null);
  const schedulableActivities = $derived(
    (plan?.activities ?? []).filter((activity) =>
      workspacePermissions.canEdit(activity.workspace_id)
    )
  );
  const skippedActivityCount = $derived(
    (plan?.activities?.length ?? 0) - schedulableActivities.length
  );

  onMount(async () => {
    try {
      const enabledConnections = await llmProviders.getEnabled();
      connections = Array.isArray(enabledConnections) ? enabledConnections : [];
      const def = connections.find(c => c.is_default);
      if (def) selectedConnectionId = def.id;
    } catch (e) { /* silent — fallback still works */ }
  });

  async function generate() {
    loading = true;
    error = '';
    plan = null;
    scheduled = false;
    scheduledOutcome = { total: 0, skipped: 0 };
    scheduleErrors = [];

    try {
      plan = await ai.planMyDay(selectedConnectionId);
    } catch (err) {
      console.error('Plan My Day failed:', err);
      error = err.message || 'Failed to generate plan. Is the LLM service running?';
    } finally {
      loading = false;
    }
  }

  function formatDuration(minutes) {
    return formatDurationMinutes(minutes);
  }

  async function addToCalendar() {
    scheduling = true;
    scheduleErrors = [];

    const user = authStore.currentUser;
    if (!user) {
      error = 'Not authenticated.';
      scheduling = false;
      return;
    }

    const scheduledDate = profileToday();

    const targets = schedulableActivities;
    const skippedAtSubmit = (plan.activities?.length ?? 0) - targets.length;
    if (targets.length === 0) {
      scheduling = false;
      return;
    }
    const promises = targets.map(async (activity) => {
      try {
        await fetchAPI(`/items/${activity.item_id}/schedule`, {
          method: 'POST',
          body: JSON.stringify({
            user_id: user.id,
            workspace_id: activity.workspace_id,
            scheduled_date: scheduledDate,
            scheduled_time: activity.time,
            duration_minutes: activity.duration_minutes,
          }),
        });
        return activity;
      } catch (err) {
        throw new Error(`Failed to schedule ${activity.item_key}: ${err.message}`);
      }
    });

    const results = await Promise.allSettled(promises);
    const failed = results
      .filter((r) => r.status === 'rejected')
      .map((r) => r.reason.message);

    if (failed.length === 0) {
      scheduledOutcome = { total: targets.length, skipped: skippedAtSubmit };
      scheduled = true;
    } else if (failed.length < results.length) {
      scheduledOutcome = { total: targets.length, skipped: skippedAtSubmit };
      scheduleErrors = failed;
      scheduled = true;
    } else {
      error = 'Failed to schedule all items.';
      scheduleErrors = failed;
    }

    scheduling = false;
  }
</script>

<div
  class="p-6"
  style="background-color: var(--ds-surface); min-height: 100vh;"
  data-testid="plan-my-day-view"
>
  <PageHeader
    icon={IconMessageChatbot}
    title={t('settings.aiFeatures.features.plan_my_day.name')}
    subtitle={t('migratedCopy.planMyDay.aiPoweredDailyPlanningBasedOnYourAssignedItems')}
  />

  <div class="max-w-3xl space-y-6">
    {#if !plan && !loading}
      <!-- Initial state: Generate button -->
      <Card variant="raised" padding="default">
        <div class="flex flex-col items-center py-8 gap-4">
          <div class="rounded-full p-4" style="background-color: var(--ds-surface-sunken);">
            <IconMessageChatbot size={32} style="color: var(--ds-text-subtle);" />
          </div>
          <p class="text-sm" style="color: var(--ds-text-subtle);">
            {t('migratedCopy.planMyDay.generateAPrioritizedDailyScheduleFromYourOpenWorkItems')}
          </p>
          {#if connections.length > 0}
            <div class="flex items-center gap-2">
              <label for="ai-model-select" class="text-xs" style="color: var(--ds-text-subtle);">{t('migratedCopy.iterationDependencies.aiModel')}</label>
              <Select
                id="ai-model-select"
                options={connections.map(conn => ({ value: conn.id, label: conn.name }))}
                bind:value={selectedConnectionId}
                size="small"
              />
            </div>
          {/if}
          <Button variant="primary" onclick={generate} dataTestid="plan-my-day-generate">
            {t('migratedCopy.planMyDay.generatePlan')}
          </Button>
        </div>
      </Card>
    {/if}

    {#if loading}
      <!-- Loading state -->
      <Card variant="raised" padding="default">
        <div class="flex flex-col items-center py-8 gap-3">
          <Spinner size="md" />
          <p class="text-sm" style="color: var(--ds-text-subtle);">{t('migratedCopy.planMyDay.generatingYourDailyPlan')}</p>
        </div>
      </Card>
    {/if}

    {#if error}
      <Card variant="outlined" padding="default">
        <div class="flex items-start gap-2">
          <AlertCircle size={16} style="color: var(--ds-text-danger); flex-shrink: 0; margin-top: 2px;" />
          <p class="text-sm" style="color: var(--ds-text-danger);" data-testid="plan-my-day-error">{error}</p>
        </div>
      </Card>
    {/if}

    {#if scheduleErrors.length > 0}
      <Card variant="outlined" padding="default">
        <p class="text-sm mb-2" style="color: var(--ds-text-danger);">{t('migratedCopy.planMyDay.someItemsFailedToSchedule')}</p>
        <ul class="text-sm space-y-1" style="color: var(--ds-text-danger);">
          {#each scheduleErrors as err}
            <li>• {err}</li>
          {/each}
        </ul>
      </Card>
    {/if}

    {#if plan && !loading && !scheduled}
      <!-- Plan review view -->
      {#if plan.summary}
        <Card variant="raised" padding="default">
          <p class="text-sm" style="color: var(--ds-text);">{plan.summary}</p>
        </Card>
      {/if}

      {#if plan.activities && plan.activities.length > 0}
        {#if schedulableActivities.length < plan.activities.length}
          <p class="text-sm text-ds-text-subtle" data-testid="plan-my-day-read-only-notice">
            {plan.activities.length - schedulableActivities.length} item{plan.activities.length - schedulableActivities.length !== 1 ? 's' : ''} cannot be scheduled because you do not have edit permission in their workspace.
          </p>
        {/if}
        <div class="space-y-2">
          {#each plan.activities as activity, i}
            <Card variant="raised" padding="default">
              <div
                class="flex items-start gap-4"
                data-testid={`plan-my-day-activity-${activity.item_id}`}
              >
                <!-- Time badge -->
                <div class="flex flex-col items-center flex-shrink-0 pt-0.5" style="min-width: 56px;">
                  <span class="text-sm font-mono font-medium" style="color: var(--ds-text);">{activity.time}</span>
                  <span class="text-xs" style="color: var(--ds-text-subtle);">{formatDuration(activity.duration_minutes)}</span>
                </div>

                <!-- Divider line -->
                <div class="flex flex-col items-center flex-shrink-0 pt-1">
                  <ColorDot size="md" color="var(--ds-icon-accent)" />
                  {#if i < plan.activities.length - 1}
                    <div class="w-px flex-1 mt-1" style="background-color: var(--ds-border); min-height: 24px;"></div>
                  {/if}
                </div>

                <!-- Content -->
                <div class="flex-1 min-w-0 pb-1">
                  <div class="flex items-center gap-2 flex-wrap">
                    <ItemKey itemKey={activity.item_key} variant="badge" />
                    <span class="text-sm truncate" style="color: var(--ds-text);">{activity.title}</span>
                  </div>
                  {#if activity.reason}
                    <DescriptionText variant="subtlest">{activity.reason}</DescriptionText>
                  {/if}
                </div>
              </div>
            </Card>
          {/each}
        </div>

        <!-- Action buttons -->
        <div class="flex items-center gap-3">
          {#if schedulableActivities.length > 0}
            <Button
              variant="primary"
              onclick={addToCalendar}
              loading={scheduling}
              icon={CalendarPlus}
              dataTestid="plan-my-day-add-calendar"
              keyboardHint="A"
              hotkeyConfig={{ key: 'a', guard: () => !scheduling && !!plan && !scheduled }}
            >
              {#if scheduling}
                Adding to Calendar...
              {:else}
                Add to Calendar
              {/if}
            </Button>
          {/if}
          <Button variant="secondary" onclick={generate} icon={RotateCcw}>
            {t('migratedCopy.planMyDay.regenerate')}
          </Button>
        </div>
      {:else}
        <Card variant="raised" padding="default">
          <p class="text-sm" style="color: var(--ds-text-subtle);">{t('migratedCopy.planMyDay.noActivitiesWereGeneratedTryAgainOrCheckThatYouHaveOpenItemsAssignedTo')}</p>
        </Card>
        <Button variant="secondary" onclick={generate} icon={RotateCcw}>
          {t('migratedCopy.planMyDay.regenerate')}
        </Button>
      {/if}
    {/if}

    {#if scheduled}
      <!-- Success state -->
      <Card variant="raised" padding="default">
        <div class="flex flex-col items-center py-6 gap-3" data-testid="plan-my-day-success">
          <div class="rounded-full p-3" style="background-color: color-mix(in srgb, var(--ds-icon-success) 15%, transparent);">
            <CheckCircle size={28} style="color: var(--ds-icon-success);" />
          </div>
          <p class="text-sm" style="color: var(--ds-text);">
            {#if scheduleErrors.length > 0}
              Scheduled {scheduledOutcome.total - scheduleErrors.length} of {scheduledOutcome.total} items{scheduledOutcome.skipped > 0 ? `; ${scheduledOutcome.skipped} skipped` : ''}
            {:else if scheduledOutcome.skipped > 0}
              Scheduled {scheduledOutcome.total} item{scheduledOutcome.total !== 1 ? 's' : ''}; {scheduledOutcome.skipped} skipped
            {:else}
              All items have been added to your calendar
            {/if}
          </p>
          <div class="flex items-center gap-3">
            <Button
              variant="primary"
              onclick={() => navigate('/personal/calendar')}
              icon={CalendarPlus}
              dataTestid="plan-my-day-view-calendar"
            >
              {t('migratedCopy.planMyDay.viewCalendar')}
            </Button>
            <Button variant="secondary" onclick={generate} icon={RotateCcw}>
              {t('migratedCopy.planMyDay.planAgain')}
            </Button>
          </div>
        </div>
      </Card>
    {/if}
  </div>
</div>
