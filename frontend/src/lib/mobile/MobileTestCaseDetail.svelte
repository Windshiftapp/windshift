<script>
  import { navigate } from '../router.js';
  import { t } from '../stores/i18n.svelte.js';
  import Lozenge from '../components/Lozenge.svelte';
  import MobileHeader from './MobileHeader.svelte';
  import MobileDetailGate from './MobileDetailGate.svelte';
  import MobileSummaryDetail from './MobileSummaryDetail.svelte';
  import { loadMobileTestCaseSummary } from './mobileTestCaseData.js';

  let { workspaceId, testId } = $props();

  let testCase = $state(null);
  let loading = $state(true);
  let errored = $state(false);
  let loadToken = 0;

  function back() {
    if (window.history.length > 1) window.history.back();
    else navigate('/m/requirements');
  }

  function openFullTestCase() {
    navigate(`/workspaces/${workspaceId}/tests/cases/${testId}`);
  }

  async function load(token) {
    loading = true;
    errored = false;
    try {
      testCase = await loadMobileTestCaseSummary(workspaceId, testId);
      if (token !== loadToken) return;
    } catch (err) {
      console.error('Failed to load test case:', err);
      if (token === loadToken) errored = true;
    } finally {
      if (token === loadToken) loading = false;
    }
  }

  $effect(() => {
    const ws = workspaceId;
    const id = testId;
    if (ws == null || id == null) return;
    const token = ++loadToken;
    testCase = null;
    load(token);
  });
</script>

<MobileHeader title={testCase?.title ?? t('requirements.mobile.testCaseTitle')} onback={back} />

<MobileDetailGate
  {loading}
  errored={errored || !testCase}
  loadingTestId="mobile-test-case-loading"
  errorTestId="mobile-test-case-error"
  errorMessage={t('requirements.mobile.testLoadError')}
  onretry={() => load(++loadToken)}
  retryDisabled={loading}
>
  <MobileSummaryDetail
    testId="mobile-test-case-detail"
    title={testCase.title}
    linkTestId="mobile-test-case-open-full"
    linkLabel={t('requirements.mobile.openFullTestCase')}
    onlink={openFullTestCase}
  >
    {#if testCase.status}
      <Lozenge color="green">{testCase.status}</Lozenge>
    {/if}
    {#if testCase.format}
      <p class="meta">{t('requirements.mobile.testFormat', { format: testCase.format })}</p>
    {/if}
    {#if testCase.priority}
      <p class="meta">{t('requirements.mobile.testPriority', { priority: testCase.priority })}</p>
    {/if}
  </MobileSummaryDetail>
</MobileDetailGate>
