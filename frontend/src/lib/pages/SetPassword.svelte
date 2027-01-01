<script>
  import { onMount } from 'svelte';
  import { currentRoute, navigate } from '../router.js';

  import { t } from '../stores/i18n.svelte.js';
  import { errorToast, successToast } from '../stores/toasts.svelte.js';
  import Button from '../components/Button.svelte';
  import TextField from '../components/TextField.svelte';
  import Logo from '../components/Logo.svelte';
  import Lock from '@lucide/svelte/icons/lock';
  import CheckCircle from '@lucide/svelte/icons/check-circle';
  import AlertCircle from '@lucide/svelte/icons/alert-circle';
  import Loader2 from '@lucide/svelte/icons/loader-2';

  function decodeRouteToken(value) {
    try {
      return decodeURIComponent(value || '');
    } catch {
      return value || '';
    }
  }

  // Router params retain percent-encoding. Decode before putting the token in
  // the JSON acceptance body; query-string verification happened to decode it
  // implicitly, which otherwise made verification pass and acceptance fail.
  let token = $derived(decodeRouteToken($currentRoute.params.token));
  let loading = $state(true);
  let verifying = $state(true);
  let success = $state(false);
  let user = $state(null);
  let error = $state(null);

  let password = $state('');
  let confirmPassword = $state('');
  let isSubmitting = $state(false);

  const isPasswordValid = $derived(password.length >= 8);
  const passwordsMatch = $derived(password === confirmPassword);
  const canSubmit = $derived(isPasswordValid && passwordsMatch && !isSubmitting);

  onMount(async () => {
    try {
      // Verify token
      const response = await fetch(`/api/auth/invitations/verify?token=${token}`);
      if (!response.ok) {
        const errorData = await response.json();
        throw new Error(errorData.message || 'Invalid or expired invitation link');
      }
      user = await response.json();
      verifying = false;
    } catch (err) {
      error = err.message;
      verifying = false;
    } finally {
      loading = false;
    }
  });

  async function handleSubmit(e) {
    if (e) e.preventDefault();
    if (!canSubmit) return;

    isSubmitting = true;
    try {
      const response = await fetch('/api/auth/invitations/accept', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json'
        },
        body: JSON.stringify({
          token,
          password
        })
      });

      if (!response.ok) {
        const errorData = await response.json();
        throw new Error(errorData.message || 'Failed to set password');
      }

      success = true;
      successToast('Password set successfully! You can now log in.');
      
      // Redirect to login after a short delay
      setTimeout(() => {
        navigate('/');
      }, 3000);
    } catch (err) {
      errorToast(err.message);
    } finally {
      isSubmitting = false;
    }
  }
</script>

<div class="min-h-screen flex flex-col items-center justify-center p-4 bg-[var(--ds-surface)]">
  <div class="w-full max-w-md bg-[var(--ds-surface-raised)] rounded-2xl shadow-xl overflow-hidden">
    <div class="p-8 flex flex-col items-center">
      <div class="mb-8">
        <Logo size="large" />
      </div>

      {#if verifying}
        <div class="flex flex-col items-center py-12" data-testid="invitation-verifying">
          <Loader2 class="w-12 h-12 text-[var(--ds-icon)] animate-spin mb-4" />
          <p class="text-[var(--ds-text-subtle)]">{t('migratedCopy.setPassword.verifyingInvitation')}</p>
        </div>
      {:else if error}
        <div class="flex flex-col items-center py-12 text-center" data-testid="invitation-error">
          <div class="w-16 h-16 bg-[var(--ds-danger-subtle)] rounded-full flex items-center justify-center mb-6 text-[var(--ds-text-danger)]">
            <AlertCircle class="w-10 h-10" />
          </div>
          <h1 class="text-2xl font-semibold text-[var(--ds-text)] mb-2">{t('migratedCopy.setPassword.invalidInvitation')}</h1>
          <p class="text-[var(--ds-text-subtle)] mb-8">{error}</p>
          <Button variant="primary" dataTestid="invitation-back-to-login" onclick={() => navigate('/')}>
            {t('migratedCopy.setPassword.backToLogin')}
          </Button>
        </div>
      {:else if success}
        <div class="flex flex-col items-center py-12 text-center" data-testid="invitation-success">
          <div class="w-16 h-16 bg-[var(--ds-success-subtle)] rounded-full flex items-center justify-center mb-6 text-[var(--ds-text-success)]">
            <CheckCircle class="w-10 h-10" />
          </div>
          <h1 class="text-2xl font-semibold text-[var(--ds-text)] mb-2">{t('migratedCopy.setPassword.passwordSet')}</h1>
          <p class="text-[var(--ds-text-subtle)] mb-8">{t('migratedCopy.setPassword.yourAccountHasBeenActivatedRedirectingYouToTheLoginPage')}</p>
          <Button variant="primary" dataTestid="invitation-login-now" onclick={() => navigate('/')}>
            {t('migratedCopy.setPassword.loginNow')}
          </Button>
        </div>
      {:else}
        <div class="w-full">
          <h1 class="text-2xl font-semibold text-[var(--ds-text)] mb-2 text-center">{t('migratedCopy.setPassword.welcome', { name: user.first_name })}</h1>
          <p class="text-[var(--ds-text-subtle)] mb-8 text-center">{t('migratedCopy.setPassword.pleaseSetAPasswordForYourAccountToGetStarted')}</p>

          <form onsubmit={handleSubmit} class="space-y-6">
            <TextField
              id="invitation-email"
              label={t('setup.emailAddress')}
              value={user.email}
              disabled
            />

            <TextField
              id="invitation-password"
              label={t('auth.newPassword')}
              type="password"
              bind:value={password}
              placeholder={t('migratedCopy.setPassword.min8Characters')}
              required
              autofocus
            />

            <TextField
              id="invitation-confirm-password"
              label={t('auth.confirmPassword')}
              type="password"
              bind:value={confirmPassword}
              placeholder={t('migratedCopy.setPassword.repeatPassword')}
              required
            />
            {#if confirmPassword && !passwordsMatch}
              <p class="text-xs text-[var(--ds-text-danger)] mt-1">{t('migratedCopy.setPassword.passwordsDontMatch')}</p>
            {/if}

            {#if password && !isPasswordValid}
              <p class="text-xs text-[var(--ds-text-danger)] mt-1">{t('migratedCopy.setPassword.passwordMustBeAtLeast8CharactersLong')}</p>
            {/if}

            <Button
              type="submit"
              variant="primary"
              class="w-full"
              disabled={!canSubmit}
              loading={isSubmitting}
              dataTestid="invitation-activate"
            >
              {t('migratedCopy.setPassword.activateAccount')}
            </Button>
          </form>
        </div>
      {/if}
    </div>
  </div>
</div>

<style>
  :global(body) {
    margin: 0;
    padding: 0;
  }
</style>
