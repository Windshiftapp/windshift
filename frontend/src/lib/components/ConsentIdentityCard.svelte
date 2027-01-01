<script>
  import { authStore } from '../stores/auth.svelte.js';
  import { t } from '../stores/i18n.svelte.js';

  let { label = null } = $props();
</script>

<div
  class="rounded-md border border-ds-border bg-ds-surface p-4"
>
  <div class="text-xs uppercase tracking-wide mb-2 text-ds-text-subtle">
    {label ?? t('migratedCopy.consentCard.signingInAs')}
  </div>
  <div class="text-sm text-ds-text">
    {authStore.currentUser?.full_name || authStore.currentUser?.username || '—'}
  </div>
  <div class="text-xs mt-1 text-ds-text-subtle">
    {authStore.currentUser?.email || ''}
  </div>
</div>
