<script>
  import { authStore } from '../stores/auth.svelte.js';

  let { label = 'You are signing in as' } = $props();
</script>

<div
  class="rounded-md border border-ds-border bg-ds-surface p-4"
>
  <div class="text-xs uppercase tracking-wide mb-2 text-ds-text-subtle">
    {label}
  </div>
  <div class="text-sm text-ds-text">
    {authStore.currentUser?.full_name || authStore.currentUser?.username || '—'}
  </div>
  <div class="text-xs mt-1 text-ds-text-subtle">
    {authStore.currentUser?.email || ''}
  </div>
</div>
