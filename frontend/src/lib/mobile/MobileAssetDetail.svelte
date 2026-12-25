<script>
  import { navigate } from '../router.js';
  import { t } from '../stores/i18n.svelte.js';
  import Lozenge from '../components/Lozenge.svelte';
  import MobileHeader from './MobileHeader.svelte';
  import MobileDetailGate from './MobileDetailGate.svelte';
  import MobileSummaryDetail from './MobileSummaryDetail.svelte';
  import { loadMobileAssetSummary } from './mobileAssetData.js';

  let { assetId } = $props();

  let asset = $state(null);
  let loading = $state(true);
  let errored = $state(false);
  let loadToken = 0;

  function back() {
    if (window.history.length > 1) window.history.back();
    else navigate('/m/requirements');
  }

  function openInAssets() {
    navigate(`/assets/${assetId}`);
  }

  async function load(token) {
    loading = true;
    errored = false;
    try {
      asset = await loadMobileAssetSummary(assetId);
      if (token !== loadToken) return;
    } catch (err) {
      console.error('Failed to load asset:', err);
      if (token === loadToken) errored = true;
    } finally {
      if (token === loadToken) loading = false;
    }
  }

  $effect(() => {
    const id = assetId;
    if (id == null) return;
    const token = ++loadToken;
    asset = null;
    load(token);
  });
</script>

<MobileHeader title={asset?.name ?? asset?.title ?? t('requirements.mobile.assetTitle')} onback={back} />

<MobileDetailGate
  {loading}
  errored={errored || !asset}
  loadingTestId="mobile-asset-loading"
  errorTestId="mobile-asset-error"
  errorMessage={t('requirements.mobile.assetLoadError')}
  onretry={() => load(++loadToken)}
  retryDisabled={loading}
>
  <MobileSummaryDetail
    testId="mobile-asset-detail"
    title={asset.name ?? asset.title}
    linkTestId="mobile-asset-open-full"
    linkLabel={t('requirements.mobile.openInAssets')}
    onlink={openInAssets}
  >
    {#if asset.status_name}
      <Lozenge color={asset.status_color || 'neutral'}>{asset.status_name}</Lozenge>
    {/if}
    {#if asset.asset_type_name}
      <p class="meta">{t('requirements.mobile.assetType', { type: asset.asset_type_name })}</p>
    {/if}
  </MobileSummaryDetail>
</MobileDetailGate>
