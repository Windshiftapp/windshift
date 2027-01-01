<script>
	// Generic OAuth consent: approve redirects with a fresh code; denial returns
	// error=access_denied.

	import { t } from '../stores/i18n.svelte.js';
	import { onMount } from 'svelte';
	import Lock from '@lucide/svelte/icons/lock';
	import { oauth } from '../api/oauth.js';
	import { currentRoute } from '../router.js';
	import ConsentCard from '../components/ConsentCard.svelte';
	import InlineMessage from '../components/InlineMessage.svelte';
	import ConsentIdentityCard from '../components/ConsentIdentityCard.svelte';
	import AuthorizeErrorScreen from '../components/AuthorizeErrorScreen.svelte';
	import Spinner from '../components/Spinner.svelte';
	import { scopeCatalogStore } from '../stores/scopeCatalog.svelte.js';

	// Scope metadata comes from the server catalog (auth.ScopeCatalog) so the
	// consent screen can group requested scopes by resource and explain every
	// one a client might request. Unknown scopes still fall back to raw names.
	let scopeMeta = $derived(Object.fromEntries(scopeCatalogStore.catalog.map((s) => [s.scope, s])));

	// Parse the query string the third-party app sent the browser with.
	const params = $derived($currentRoute.query || {});

	let info = $state(/** @type {null | {
		client_id: string,
		client_display_name: string,
		redirect_uri: string,
		granted_scopes: string[],
		state: string,
		code_challenge?: string,
		code_challenge_method?: string,
		resource?: string,
	}} */ (null));
	let infoLoading = $state(true);
	let infoError = $state('');
	let working = $state(false);
	let actionError = $state('');

	onMount(async () => {
		scopeCatalogStore.load();
		try {
			info = await oauth.authorizeInfo({
				client_id: params.client_id || '',
				redirect_uri: params.redirect_uri || '',
				response_type: params.response_type || 'code',
				scope: params.scope || '',
				state: params.state || '',
				code_challenge: params.code_challenge || '',
				code_challenge_method: params.code_challenge_method || '',
				resource: params.resource || '',
			});
		} catch (err) {
			console.error('OAuth /info failed', err);
			infoError = err?.data?.error || err?.message || t('migratedCopy.oauthAuthorize.invalidRequest');
		} finally {
			infoLoading = false;
		}
	});

	function approveBody() {
		return {
			client_id: info.client_id,
			redirect_uri: info.redirect_uri,
			response_type: 'code',
			scope: info.granted_scopes.join(' '),
			state: info.state,
			code_challenge: info.code_challenge || '',
			code_challenge_method: info.code_challenge_method || '',
			resource: info.resource || '',
		};
	}

	async function approve() {
		if (working) return;
		working = true;
		actionError = '';
		try {
			const resp = await oauth.authorizeApprove(approveBody());
			if (resp?.redirect_to) {
				window.location.replace(resp.redirect_to);
				return;
			}
			actionError = t('migratedCopy.oauthAuthorize.missingRedirect');
		} catch (err) {
			console.error('OAuth approve failed', err);
			actionError = err?.data?.error_description || err?.data?.error || err?.message || t('migratedCopy.consentCard.approvalFailed');
		} finally {
			working = false;
		}
	}

	async function deny() {
		if (working) return;
		working = true;
		actionError = '';
		try {
			const resp = await oauth.authorizeDeny(approveBody());
			if (resp?.redirect_to) {
				window.location.replace(resp.redirect_to);
				return;
			}
		} catch (err) {
			console.warn('OAuth deny audit failed (continuing)', err);
		} finally {
			working = false;
		}
	}
</script>

{#if infoLoading}
	<div
		class="min-h-screen flex items-center justify-center"
		style="background-color: var(--ds-surface);"
	>
		<Spinner />
	</div>
{:else if infoError}
	<AuthorizeErrorScreen testId="oauth-authorize-error" title={t('migratedCopy.oauthAuthorize.cannotAuthorizeThisRequest')}>
		<p class="text-sm" style="color: var(--ds-text);">{infoError}</p>
		<p class="text-xs mt-3" style="color: var(--ds-text-subtle);">
			{t('migratedCopy.oauthAuthorize.thisUsuallyMeansTheRedirectingAppsRequestIsMalformedUnknownClientIdMis')}
		</p>
	</AuthorizeErrorScreen>
{:else if info}
	<ConsentCard
		icon={Lock}
		title={t('migratedCopy.oauthAuthorize.authorizeApp', { name: info.client_display_name })}
		scopes={info.granted_scopes}
		{scopeMeta}
		error={actionError}
		onAllow={approve}
		onDeny={deny}
		loading={working}
	>
		{#snippet subtitleSnippet()}
			<InlineMessage message={t('migratedCopy.oauthAuthorize.request')} strong={{ name: info.client_display_name }} />
		{/snippet}
		<ConsentIdentityCard />

		<div
			class="rounded-md border p-4"
			style="border-color: var(--ds-border); background-color: var(--ds-surface);"
		>
			<div class="text-xs uppercase tracking-wide mb-2" style="color: var(--ds-text-subtle);">
				{t('migratedCopy.oauthAuthorize.afterYouApprove')}
			</div>
			<p class="text-sm" style="color: var(--ds-text);">
				{t('migratedCopy.oauthAuthorize.windshiftWillCreateADedicatedAgentForThisAppAndIssueApiTokensItCanUseT')}
			</p>
			<p class="text-xs mt-2" style="color: var(--ds-text-subtle);">
				{t('migratedCopy.oauthAuthorize.browserWillRedirectTo')} <code class="break-all">{info.redirect_uri}</code>
			</p>
		</div>
	</ConsentCard>
{/if}
