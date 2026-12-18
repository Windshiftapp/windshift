<script>
  import { onMount } from 'svelte';
  import BellRing from '@lucide/svelte/icons/bell-ring';
  import Toggle from '../components/Toggle.svelte';
  import { workspaceAlerts } from '../api/workspaceAlerts.js';
  import { errorToast } from '../stores/toasts.svelte.js';
  import { t } from '../stores/i18n.svelte.js';

  let subscriptions = $state([]);
  let saving = $state(false);

  onMount(async () => {
    try {
      subscriptions = (await workspaceAlerts.listMine()) ?? [];
    } catch (err) {
      errorToast(err?.message || t('workspaceSettings.alerting.loadFailed'));
    }
  });

  async function setEnabled(subscription, enabled) {
    subscription.muted = !enabled;
    saving = true;
    try {
      await workspaceAlerts.setMuted(subscription.workspace_id, !enabled);
    } catch (err) {
      subscription.muted = enabled;
      errorToast(err?.message || t('workspaceSettings.alerting.saveFailed'));
    } finally {
      saving = false;
    }
  }
</script>

{#if subscriptions.length > 0}
  <div class="mt-8" data-testid="profile-workspace-alerts">
    <h2 class="text-lg font-medium flex items-center gap-2" style="color: var(--ds-text);">
      <BellRing class="h-5 w-5" style="color: var(--ds-text-subtle);" />
      {t('workspaceSettings.alerting.profileTitle')}
    </h2>
    <p class="text-sm mb-4" style="color: var(--ds-text-subtle);">{t('workspaceSettings.alerting.profileDescription')}</p>
    <div class="space-y-3">
      {#each subscriptions as subscription (subscription.workspace_id)}
        <Toggle
          checked={!subscription.muted}
          label={subscription.workspace_name}
          disabled={saving}
          onchange={(enabled) => setEnabled(subscription, enabled)}
          dataTestid={`profile-workspace-alert-${subscription.workspace_id}`}
        />
      {/each}
    </div>
  </div>
{/if}
