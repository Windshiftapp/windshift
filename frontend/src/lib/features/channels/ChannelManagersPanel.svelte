<script>
  import ChannelManagersTab from '../../settings/ChannelManagersTab.svelte';

  let { channel } = $props();
</script>

<div class="px-16 py-8">
  <ChannelManagersTab
    channelId={channel.id}
    channelName={channel.name}
    isDefault={channel.is_default}
  />
</div>
