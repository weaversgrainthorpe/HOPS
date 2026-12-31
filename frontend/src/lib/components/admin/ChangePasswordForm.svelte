<script lang="ts">
  import { errorReason, isSignedOut } from '#lib/utils/errors.ts';
  import Icon from '@iconify/svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import PasswordField from '#lib/components/shared/PasswordField.svelte';
  import { changePassword } from '#lib/utils/api.ts';
  import { validateNewPassword, validateMatch, NEW_PASSWORD_WORDS } from '#lib/utils/validation.ts';
  import { isBackendOffline } from '#lib/stores/backendStatus.ts';
  import { clearMustChangePassword } from '#lib/stores/auth.ts';
  import { toast } from '#lib/stores/toast.ts';

  interface Props {
    /** Forced first-login flow: shows the default-password notice and says "Set password". */
    forced?: boolean;
    /** Called ~1.5s after a successful change (the forced dialog closes itself then). */
    onDone?: () => void;
  }

  let { forced = false, onDone }: Props = $props();

  let currentPassword = $state('');
  let newPassword = $state('');
  let confirmPassword = $state('');
  let error = $state('');
  let success = $state(false);
  let isSubmitting = $state(false);
  /** Set a password was clicked: every box's problem shows, an empty one's too (Task 5.A8c, S1 and S5). */
  let tried = $state(false);

  // Derived validation states
  // THE new-password rule, shared with the Restore dialog (matches the server's auth.ValidateNewPassword).
  let newPasswordValidation = $derived(validateNewPassword(newPassword));
  let confirmValidation = $derived(validateMatch(newPassword, confirmPassword, 'passwords'));
  // Each problem is said once, under its own box, as a sentence (Task 5.A8c, S1): never again at the bottom. An empty
  // box gets HOPS's own words when Set password is clicked (the form has novalidate: never the browser's, S5).
  const currentProblem = $derived(tried && !currentPassword ? 'Type the current password.' : '');
  const newProblem = $derived(
    (newPassword || tried) && !newPasswordValidation.valid
      ? (newPasswordValidation.message ?? '')
      : tried && newPassword && newPassword === currentPassword
        ? 'The new password must be different from the current password.'
        : ''
  );
  const confirmProblem = $derived(
    tried && !confirmPassword ? 'Type the new password again.' : confirmPassword && !confirmValidation.valid ? (confirmValidation.message ?? '') : ''
  );

  async function handleSubmit(e: Event) {
    e.preventDefault();
    error = '';
    success = false;
    tried = true;
    if (currentProblem || newProblem || confirmProblem) return;

    isSubmitting = true;

    try {
      await changePassword(currentPassword, newPassword);
      success = true;
      currentPassword = '';
      newPassword = '';
      confirmPassword = '';
      tried = false;
      clearMustChangePassword();
      // The first sign-in's dialog closes by itself: the established Saved toast says it was set (Task 5.A8c, S2).
      if (onDone)
        setTimeout(() => {
          toast.success('Saved "Password"');
          onDone();
        }, 1500);
    } catch (err) {
      error = err instanceof Error && err.message && !isSignedOut(err) ? err.message : `The password wasn't changed: ${errorReason(err)}`;
      // Signed out, Settings takes this form away and asks for the password: said beside it, so it's known which one.
      if (isSignedOut(err)) toast.error(error);
    } finally {
      isSubmitting = false;
    }
  }
</script>

{#if success}
  <div class="success-message" role="status">
    <Icon icon="mdi:check-circle-outline" width={forced ? 48 : 22} />
    <p>
      Saved "Password".
      {#if !forced}You're still signed in here; every other browser and device has been signed out.{/if}
    </p>
  </div>
{/if}
{#if !(forced && success)}
  {#if forced}
    <div class="alert-warning forced-notice" role="alert">
      <Icon icon="mdi:alert-outline" width="20" />
      <span>The password you signed in with was only for getting in. Choose your own to continue.</span>
    </div>
  {/if}
  <form id="change-password-form" onsubmit={handleSubmit} novalidate>
    <div class="form-group">
      <label for="current-password">Current password</label>
      <PasswordField id="current-password" bind:value={currentPassword} required autocomplete="current-password" disabled={isSubmitting} invalid={!!currentProblem} />
      {#if currentProblem}
        <span class="field-error">{currentProblem}</span>
      {/if}
    </div>

    <div class="form-group">
      <label for="new-password">New password</label>
      <PasswordField
        id="new-password"
        bind:value={newPassword}
        required
        autocomplete="new-password"
        describedby="password-rules"
        disabled={isSubmitting}
        invalid={!!newProblem}
      />
      <span class="hint" id="password-rules">{NEW_PASSWORD_WORDS}, and different from the current password.</span>
      {#if newProblem}
        <span class="field-error">{newProblem}</span>
      {/if}
    </div>

    <div class="form-group">
      <label for="confirm-password">Confirm new password</label>
      <PasswordField
        id="confirm-password"
        bind:value={confirmPassword}
        required
        autocomplete="new-password"
        disabled={isSubmitting}
        invalid={!!confirmProblem}
      />
      {#if confirmProblem}
        <span class="field-error">{confirmProblem}</span>
      {/if}
    </div>

    {#if error}
      <div class="error-message" role="alert">
        <Icon icon="mdi:alert-circle-outline" width="18" />
        {error}
      </div>
    {/if}

    <div class="form-actions">
      <Button type="submit" icon="mdi:key" loading={isSubmitting} disabled={$isBackendOffline}>{isSubmitting ? 'Changing…' : forced ? 'Set password' : 'Change password'}</Button>
    </div>
  </form>
{/if}

<style>
  form {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }

  .form-group {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
  }

  .error-message {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.75rem;
    background: color-mix(in srgb, var(--color-error) 15%, transparent);
    color: var(--color-error-text);
    border-radius: 0.375rem;
    font-size: var(--font-small);
  }

  /* The look is app.css .alert-warning with the warning icon (CA3-12); this only lays it out. */
  .forced-notice {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    margin-bottom: 1rem;
  }

  .success-message {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    padding: 0.75rem;
    margin-bottom: 1rem;
    color: var(--color-success);
    background: color-mix(in srgb, var(--color-success) 12%, transparent);
    border-radius: 0.375rem;
  }

  .success-message p {
    margin: 0;
    font-size: var(--font-small);
    font-weight: 500;
    color: var(--text-primary);
  }

  .form-actions {
    display: flex;
    justify-content: flex-end;
  }

  /* .btn-primary, .btn-secondary styles are defined globally in app.css */
  /* .spin animation is defined globally in app.css */
</style>
