<script lang="ts">
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { onMount, tick } from 'svelte';
  import Icon from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import Modal from '$lib/components/shared/Modal.svelte';
  import PasswordField from '$lib/components/shared/PasswordField.svelte';
  import { login, loginError, isLoggingIn, signInNotice } from '$lib/stores/auth';

  // Sign in without leaving the page: the dashboard pencil, and Settings (the gear). The password
  // goes through the auth store's login(), so the session cookie + CSRF flow is the same everywhere.
  // HOPS has one admin and no way to add or rename one, so the box asks only for the password
  // (owner, 2026-12-13).
  interface Props {
    onSuccess: () => void;
    onCancel: () => void;
    /** One line saying what signing in is for. */
    intro?: string;
  }

  let { onSuccess, onCancel, intro = 'Sign in to edit this dashboard.' }: Props = $props();

  // Per-instance ids: two dialogs must never share a form id (the footer's Sign in button finds
  // its form by id, so a duplicate would submit the wrong one).
  const uid = $props.id();
  const dialogId = `login-dialog-${uid}`;
  const formId = `login-dialog-form-${uid}`;
  const passwordId = `login-password-${uid}`;

  // For password managers only: a password-only form carries a hidden name so the browser can save
  // and fill the password against it. The sign-in never reads it. It is the name a new HOPS gives
  // its admin; the server isn't asked for the real one, so nothing new is shown to someone who
  // isn't signed in.
  const passwordManagerName = 'admin';

  let password = $state('');
  let passwordEl = $state<HTMLInputElement | null>(null);

  // A failure from before this dialog opened is not this dialog's failure.
  onMount(() => loginError.set(''));

  async function handleSubmit(e: Event) {
    e.preventDefault();
    if ($isLoggingIn) return;
    // The dialog shows the reason itself ($loginError), so login() sends no second copy to a toast.
    const ok = await login(password, { quietErrors: true });
    if (ok) {
      password = '';
      onSuccess();
      return;
    }
    // Never a silent failure: the reason (wrong password, server unreachable, rate-limited) is
    // shown below, in the dialog, which stays open. The fields were disabled during the attempt
    // (which drops focus); put the cursor back in the password to try again.
    await tick();
    passwordEl?.focus();
    passwordEl?.select();
  }

  function cancel() {
    if ($isLoggingIn) return;
    onCancel();
  }
</script>

<Modal
  id={dialogId}
  title="Sign in"
  titleIcon="mdi:account-key"
  onClose={cancel}
  size="small"
  zIndex="var(--z-modal-overlay)"
  initialFocus={`#${passwordId}`}
>
  <p class="intro">{intro}</p>
  {#if $signInNotice}
    <p class="sign-in-notice status-banner boxed tone-info" role="status">
      <Icon icon="mdi:information-outline" width="18" />
      <span>{$signInNotice}</span>
    </p>
  {/if}
  <form id={formId} onsubmit={handleSubmit}>
    <input type="text" name="username" value={passwordManagerName} autocomplete="username" hidden />

    <div class="form-group">
      <label for={passwordId}>Password</label>
      <PasswordField
        id={passwordId}
        bind:value={password}
        required
        autocomplete="current-password"
        disabled={$isLoggingIn}
        bind:inputEl={passwordEl}
      />
    </div>

    {#if $loginError}
      <div class="error-message" role="alert">
        <Icon icon="mdi:alert-circle-outline" width="18" />
        <span>{$loginError}</span>
      </div>
    {/if}
  </form>

  <details class="forgot">
    <summary>Forgot password?</summary>
    <p>
      On the computer that runs HOPS, run the HOPS program with <code>reset-password</code> — for
      example <code>sudo /opt/hops/hops reset-password</code> on Linux,
      <code>docker exec hops ./hops reset-password</code> in Docker, or
      <code>.\hops-windows-amd64.exe reset-password</code> from the HOPS folder on Windows (as
      Administrator). It finds your data, prints a temporary password and signs out every browser;
      sign in with it and choose a new password.
    </p>
  </details>

  {#snippet footer()}
    <div class="modal-actions">
      <ActionButton action="cancel" onclick={cancel} disabled={$isLoggingIn} />
      <Button type="submit" form={formId} loading={$isLoggingIn}>Sign in</Button>
    </div>
  {/snippet}
</Modal>

<style>
  /* The look is app.css .status-banner (boxed, information): the theme's colours. */
  .sign-in-notice {
    align-items: flex-start;
    margin: 0 0 1rem 0;
    padding: 0.625rem 0.75rem;
    font-size: var(--font-small);
  }

  .intro {
    margin: 0 0 1rem 0;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }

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

  .forgot {
    margin-top: 1rem;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
  }

  .forgot summary {
    cursor: pointer;
    width: fit-content;
  }

  .forgot p {
    margin: 0.5rem 0 0 0;
    line-height: 1.5;
  }

  .forgot code {
    font-size: var(--font-tiny);
  }

  .modal-actions {
    display: flex;
    gap: 0.75rem;
    justify-content: flex-end;
    width: 100%;
  }

  /* .btn-primary, .btn-secondary and .spin are defined globally in app.css */
</style>
