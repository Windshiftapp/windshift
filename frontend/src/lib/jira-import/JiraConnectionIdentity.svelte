<script>
  import Cloud from '@lucide/svelte/icons/cloud';
  import Server from '@lucide/svelte/icons/server';
  import { t } from '../stores/i18n.svelte.js';

  let { name = '', email = '', dataCenter = false, grow = true } = $props();
</script>

<div class="flex items-center gap-3">
  <div
    class="w-10 h-10 rounded-lg flex items-center justify-center {dataCenter ? 'bg-ds-accent-purple-subtler' : 'bg-ds-accent-blue-subtler'}"
  >
    {#if dataCenter}
      <Server class="w-5 h-5 text-ds-text-accent-purple" />
    {:else}
      <Cloud class="w-5 h-5 text-ds-text-accent-blue" />
    {/if}
  </div>
  <div class={grow ? 'flex-1' : ''}>
    <div class="flex items-center gap-2">
      <p class="text-ds-text">
        {name || (dataCenter ? t('jiraImport.deploymentType.datacenter') : t('jiraImport.deploymentType.cloud'))}
      </p>
      <span
        class="text-xs px-1.5 py-0.5 rounded {dataCenter ? 'bg-ds-accent-purple-subtler text-ds-text-accent-purple' : 'bg-ds-accent-blue-subtler text-ds-text-accent-blue'}"
      >
        {dataCenter ? t('jiraImport.deploymentType.datacenter') : t('jiraImport.deploymentType.cloud')}
      </span>
    </div>
    {#if !dataCenter && email}
      <p class="text-sm text-ds-text-subtle">{email}</p>
    {/if}
  </div>
</div>
