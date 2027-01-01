<script>
	// /cli/authorize?... — the consent screen for the `ws init` CLI flow.
	// Shares the ConsentCard layout with OAuthAuthorize.svelte so both
	// "external thing wants to act on your behalf" experiences look the same.
	//
	// Pairs with internal/handlers/cli_auth.go.

	import { t } from '../stores/i18n.svelte.js';
	import { onMount } from 'svelte';
	import Terminal from '@lucide/svelte/icons/terminal';
	import Shield from '@lucide/svelte/icons/shield';
	import { cliAuth } from '../api/users.js';
	import { currentRoute } from '../router.js';
	import ConsentCard from '../components/ConsentCard.svelte';
	import InlineMessage from '../components/InlineMessage.svelte';
	import ConsentIdentityCard from '../components/ConsentIdentityCard.svelte';
	import AuthorizeErrorScreen from '../components/AuthorizeErrorScreen.svelte';
	import Button from '../components/Button.svelte';
	import Spinner from '../components/Spinner.svelte';
	import { scopeCatalogStore } from '../stores/scopeCatalog.svelte.js';

	// Scope metadata comes from the server catalog (auth.ScopeCatalog) so the
	// consent screen can group requested scopes by resource and explain every
	// one a client might request. Unknown scopes still fall back to raw names.
	let scopeMeta = $derived(Object.fromEntries(scopeCatalogStore.catalog.map((s) => [s.scope, s])));

	let params = $derived($currentRoute.query || {});
	let callbackURL = $derived(params.callback || '');
	let routeState = $derived(params.state || '');
	let hostname = $derived(params.hostname || t('migratedCopy.cliAuthorize.thisMachine'));
	let agentName = $derived(params.agent_name || 'ws-cli');
	let scopes = $derived(
		params.scope
			? params.scope
					.split(',')
					.map((s) => s.trim())
					.filter(Boolean)
			: []
	);

	let caps = $state(null);
	let capsLoading = $state(true);
	let working = $state(false);
	let completed = $state(false);
	let error = $state('');

	onMount(async () => {
		scopeCatalogStore.load();
		try {
			caps = await cliAuth.capabilities();
		} catch (err) {
			console.error('Failed to load CLI capabilities', err);
			error = t('migratedCopy.cliAuthorize.unreachable');
		} finally {
			capsLoading = false;
		}
	});

	function buildCallback(extra) {
		try {
			const url = new URL(callbackURL);
			for (const [k, v] of Object.entries(extra)) {
				url.searchParams.set(k, v);
			}
			return url.toString();
		} catch {
			return null;
		}
	}

	function paramsComplete() {
		return callbackURL && routeState && agentName;
	}

	async function approve() {
		if (working || completed) return;
		working = true;
		error = '';
		try {
			const resp = await cliAuth.approve({
				callback_url: callbackURL,
				state: routeState,
				hostname: params.hostname || '',
				agent_name: agentName,
				first_name: 'ws-cli',
				last_name: params.hostname || 'agent',
				scopes,
				// A `ws init --refresh` authorize URL asks the server to rotate
				// this machine's token instead of adding another live one.
				replace_existing: params.refresh === '1',
			});
			const redirect = buildCallback({
				code: resp.code,
				state: resp.state,
				result: 'ok',
			});
			if (!redirect) {
				error = t('migratedCopy.cliAuthorize.invalidCallback');
				return;
			}
			completed = true;
			window.location.replace(redirect);
		} catch (err) {
			console.error('CLI approve failed', err);
			error = err?.data?.error || err?.message || t('migratedCopy.consentCard.approvalFailed');
		} finally {
			working = false;
		}
	}

	async function deny() {
		if (working || completed) return;
		working = true;
		error = '';
		try {
			await cliAuth.deny({
				hostname: params.hostname || '',
				agent_name: agentName,
			});
		} catch (err) {
			console.warn('CLI deny audit failed (continuing)', err);
		}
		const redirect = buildCallback({ state: routeState, result: 'denied' });
		completed = true;
		if (redirect) {
			window.location.replace(redirect);
		} else {
			working = false;
		}
	}
</script>

{#if capsLoading}
	<div
		class="min-h-screen flex items-center justify-center"
		style="background-color: var(--ds-surface);"
	>
		<Spinner />
	</div>
{:else if !paramsComplete()}
	<AuthorizeErrorScreen testId="cli-parameters-error" title={t('migratedCopy.cliAuthorize.cliParametersMissing')}>
		<p class="text-sm" style="color: var(--ds-text);">
			<InlineMessage message={t('migratedCopy.cliAuthorize.missingParameters')} code={{ cli: 'ws' }} />
		</p>
	</AuthorizeErrorScreen>
{:else if !caps?.auto_onboarding_enabled}
	<div
		class="min-h-screen flex items-center justify-center px-4 py-10"
		style="background-color: var(--ds-surface);"
		data-testid="cli-disabled"
	>
		<div
			class="w-full max-w-lg rounded-lg border p-6 shadow-sm"
			style="background-color: var(--ds-surface-raised); border-color: var(--ds-border);"
		>
			<div class="flex items-center gap-3 mb-4">
				<Shield size={22} style="color: var(--ds-text-subtle);" />
				<h1 class="text-lg font-medium" style="color: var(--ds-text);">
					{t('migratedCopy.cliAuthorize.automaticSetupIsDisabledOnThisInstance')}
				</h1>
			</div>
			<p class="text-sm mb-3" style="color: var(--ds-text-subtle);">
				{#if error}
					{error}
				{:else if !caps?.agents_enabled}
					{t('migratedCopy.cliAuthorize.agentsDisabled')}
				{:else if !caps?.manual_tokens_enabled}
					{t('migratedCopy.cliAuthorize.tokensDisabled')}
				{:else}
					{t('migratedCopy.cliAuthorize.setupUnavailable')}
				{/if}
			</p>
			{#if caps?.manual_tokens_enabled}
				<p class="text-sm" style="color: var(--ds-text-subtle);">{t('migratedCopy.cliAuthorize.youCanStillSetUpTheCliManually')}</p>
				<ol class="text-sm list-decimal ml-5 mt-2 space-y-1" style="color: var(--ds-text);">
					<li>{t('migratedCopy.cliAuthorize.cancelThisFlowTheCliWillFallBackToManual')}</li>
					<li><InlineMessage message={t('migratedCopy.cliAuthorize.runCommand')} code={{ command: 'ws init --manual' }} /></li>
					<li>{t('migratedCopy.cliAuthorize.createAPersonalApiTokenInYourProfileAndPasteItWhenPrompted')}</li>
				</ol>
			{:else}
				<p class="text-sm" style="color: var(--ds-text-subtle);">
					{t('migratedCopy.cliAuthorize.pleaseAskYourAdministratorToEnableUserManagedAgentsOrApiTokenCreation')}
				</p>
			{/if}
			<div class="mt-4 flex justify-end">
				<Button variant="default" onclick={deny} disabled={working}>{t('common.close')}</Button>
			</div>
		</div>
	</div>
{:else}
	<ConsentCard
		icon={Terminal}
		title={t('migratedCopy.cliAuthorize.authorizeWindshiftCli')}
		{scopes}
		{scopeMeta}
		{error}
		onAllow={approve}
		onDeny={deny}
		loading={working}
		disabled={completed}
	>
		{#snippet subtitleSnippet()}
			<InlineMessage message={t('migratedCopy.cliAuthorize.connectionRequest')} code={{ cli: 'ws' }} strong={{ hostname }} />
		{/snippet}
		<ConsentIdentityCard />

		<div
			class="rounded-md border p-4"
			style="border-color: var(--ds-border); background-color: var(--ds-surface);"
		>
			<div class="text-xs uppercase tracking-wide mb-2" style="color: var(--ds-text-subtle);">
				{t('migratedCopy.cliAuthorize.agentThatWillBeCreatedReused')}
			</div>
			<div class="text-sm font-mono" style="color: var(--ds-text);">{agentName}</div>
			<div class="text-xs mt-2" style="color: var(--ds-text-subtle);">
				{t('migratedCopy.cliAuthorize.theCliWillActAsThisAgentUserOnYourBehalfYouCanRevokeItAnyTimeFromYourP')}
			</div>
		</div>
	</ConsentCard>
{/if}
