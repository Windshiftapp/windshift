<script>
  import { t } from '../../stores/i18n.svelte.js';
  import GenericManager from '../../managers/GenericManager.svelte';

  let {
    actions = [],
    loading = false,
    oncreate,
    onedit,
    ontoggle,
    ondelete,
    onviewlogs,
  } = $props();

  const triggerLabels = {
    asset_created: 'Asset Created',
    asset_updated: 'Asset Updated',
    asset_status_changed: 'Status Changed',
    manual: 'Manual',
  };
</script>

<GenericManager
  {actions}
  {loading}
  {triggerLabels}
  headerTitle="Automations"
  headerSubtitle={t('migratedCopy.assetActionsManager.automateWorkflowsTriggeredByAssetEvents')}
  emptyStateDescription="Create an action to automate workflows when assets are created or updated."
  {oncreate}
  {onedit}
  {ontoggle}
  {ondelete}
  {onviewlogs}
/>