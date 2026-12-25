<script>
  import { onMount } from 'svelte';
  import IconSettings from '@tabler/icons-svelte-runes/icons/settings';
  import IconUsers from '@tabler/icons-svelte-runes/icons/users';
  import { currentRoute } from '../../router.js';
  import { channels } from '../../api/channels.js';
  import { t } from '../../stores/i18n.svelte.js';
  import { errorToast } from '../../stores/toasts.svelte.js';
  import { isSystemAdmin } from '../../stores/permissions.svelte.js';
  import { channelCategoriesStore } from '../../stores/channelCategories.js';
  import ChannelAdminShell from './ChannelAdminShell.svelte';
  import ChannelAdminSettings from './ChannelAdminSettings.svelte';
  import ChannelPortalConfig from './ChannelPortalConfig.svelte';
  import CustomerPolicyEditor from '../../customer/CustomerPolicyEditor.svelte';
  import ChannelManagersPanel from './ChannelManagersPanel.svelte';
  import {
    channelBasicFormData,
    loadPortalConnectedMailboxes,
    parseChannelConfig,
    portalChannelFormData,
    runChannelSettingsSave,
  } from './channelAdmin.js';

  let channel = $state(null);
  let loading = $state(true);
  let saving = $state(false);
  let activeTab = $state('settings');
  let loadSequence = 0;

  let portalConfigRef = $state(null);

  let channelFormData = $state({
    name: '',
    description: '',
    category_id: null,
  });

  let portalFormData = $state({
    slug: '',
    workspace_ids: [],
    enabled: false,
    title: '',
    description: '',
    registration_mode: 'open',
    allowed_domains: '',
    presentation: 'classic',
    navigation: [],
    default_module: '',
  });

  // Email channels with an intake linked to this portal.
  let connectedMailboxes = $state([]);

  let channelId = $derived(parseInt($currentRoute.path.match(/\/admin\/channels\/(\d+)\/portal/)?.[1]));

  onMount(async () => {
    await channelCategoriesStore.init();
  });

  $effect(() => {
    const id = channelId;
    if (Number.isInteger(id) && id > 0) void loadChannel(id);
  });

  async function loadChannel(id) {
    const requestSequence = ++loadSequence;
    try {
      loading = true;
      const loadedChannel = await channels.get(id);
      if (loadedChannel.type !== 'portal' || loadedChannel.direction !== 'inbound') {
        throw new Error('This route requires an inbound portal channel');
      }
      const config = parseChannelConfig(loadedChannel.config);
      if (requestSequence !== loadSequence) return;
      channel = loadedChannel;

      channelFormData = channelBasicFormData(channel);
      portalFormData = portalChannelFormData(config, channel);
      await loadConnectedMailboxes(id, requestSequence);
    } catch (err) {
      if (requestSequence !== loadSequence) return;
      console.error('Failed to load channel:', err);
      channel = null;
      errorToast(err.message || t('channel.failedToLoad', 'Failed to load channel'));
    } finally {
      if (requestSequence === loadSequence) loading = false;
    }
  }

  // Email channels linked to this portal. Best-effort: a load failure leaves
  // the previous (or empty) list rather than blocking the settings page.
  async function loadConnectedMailboxes(portalId, requestSequence) {
    try {
      const linked = await loadPortalConnectedMailboxes(portalId);
      if (requestSequence !== loadSequence) return;
      connectedMailboxes = linked;
    } catch (err) {
      console.error('Failed to load connected mailboxes:', err);
      if (requestSequence === loadSequence) connectedMailboxes = [];
    }
  }

  async function handleSaveSettings() {
    await runChannelSettingsSave({
      channel,
      channelFormData,
      configRef: portalConfigRef,
      enabled: portalFormData.enabled,
      setSaving: (value) => { saving = value; },
      loadChannel,
      channelId,
    });
  }

  let tabs = $derived([
    { id: 'settings', label: () => t('channel.configuration'), icon: IconSettings },
    ...($isSystemAdmin
      ? [{ id: 'managers', label: () => t('channel.managers'), icon: IconUsers }]
      : []),
  ]);
</script>

<ChannelAdminShell
  {loading}
  {channel}
  bind:activeTab
  {tabs}
  subtitle={t('channels.portal', 'Portal Channel')}
  openUrl={portalFormData.slug ? `/portal/${portalFormData.slug}` : ''}
  openLabel={t('channel.openPortal')}
>
  {#snippet children(tabId)}
    {#if tabId === 'settings'}
      <ChannelAdminSettings bind:channelFormData {saving} onSave={handleSaveSettings}>
        <ChannelPortalConfig
          {channelId}
          bind:this={portalConfigRef}
          bind:formData={portalFormData}
          {connectedMailboxes}
        />
        <CustomerPolicyEditor kind="portal" resourceId={channelId} />
      </ChannelAdminSettings>
    {:else if tabId === 'managers' && $isSystemAdmin}
      <ChannelManagersPanel {channel} />
    {/if}
  {/snippet}
</ChannelAdminShell>
