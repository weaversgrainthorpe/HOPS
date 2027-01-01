<script lang="ts">
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import { onMount, tick } from 'svelte';
  import Icon from '@iconify/svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import Modal from '#lib/components/shared/Modal.svelte';
  import PasswordField from '#lib/components/shared/PasswordField.svelte';
  import { login, loginError, isLoggingIn } from '#lib/stores/auth.ts';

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

  /** The password box left empty (Task 5.A8c, S5): HOPS's own words, never the browser's. */
  let emptyProblem = $state('');

  async function handleSubmit(e: Event) {
    e.preventDefault();
    if ($isLoggingIn) return;
    emptyProblem = password ? '' : 'Type the password, then click Sign in.';
    if (emptyProblem) {
      passwordEl?.focus();
      return;
    }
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
  <form id={formId} onsubmit={handleSubmit} novalidate>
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

    {#if emptyProblem || $loginError}
      <div class="error-message" role="alert">
        <Icon icon="mdi:alert-circle-outline" width="18" />
        <span>{emptyProblem || $loginError}</span>
      </div>
    {/if}
  </form>

  <!-- Always shown, and true whenever it is read (Task 5.B1b, U3): the server never tells a page that isn't signed in
       whether HOPS still has its first password. -->
  <p class="forgot" data-testid="first-password">
    The first sign-in on a new HOPS: the password is <code>admin</code>, and HOPS then asks you to choose a password of your own.
  </p>

  <details class="forgot">
    <summary>Forgot password?</summary>
    <!-- The same on every HOPS: the server tells a page that isn't signed in nothing about the computer. The lines are
         DEPLOY-DETAILS.md › Forgotten password's. -->
    <p>On the computer that runs HOPS, type the line for how you installed it:</p>
    <ul>
      <li>Linux, with the install command, in a terminal: <code>sudo /opt/hops/hops reset-password</code></li>
      <li>
        Windows, with the install command, in PowerShell opened as administrator (click Start, type powershell, click
        Run as administrator on the right, then click Yes):
        <code>& 'C:\Program Files\HOPS\hops.exe' reset-password</code>
      </li>
      <li>
        Mac, with the install command, in Terminal (press Cmd+Space, type terminal and press Return; if it asks for a
        password, type your Mac's: nothing shows as you type it):
        <code>sudo "/Library/Application Support/HOPS/hops" reset-password</code>
      </li>
      <li>Docker, in a terminal: <code>docker exec hops ./hops reset-password</code></li>
      <li>
        A program you start yourself, in its folder: <code>./&lt;program_name&gt; reset-password</code> on Linux or a Mac,
        with your program's name in place of <code>&lt;program_name&gt;</code>, such as <code>hops-linux-amd64</code>;
        <code>.\hops-windows-amd64.exe reset-password</code> in PowerShell on Windows
      </li>
    </ul>
    <p>
      It finds your data, prints a temporary password and signs out every browser. Sign in with that password, and HOPS
      asks you to choose a new one.
    </p>
    <p>
      More than one HOPS on that computer? Type the same line with <code>--data '&lt;data_folder&gt;'</code> at its end, with
      your data folder, such as <code>/home/sam/hops/data</code>, in place of <code>&lt;data_folder&gt;</code>. With Docker,
      put your container's name in place of the first <code>hops</code> instead.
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
    margin: 1rem 0 0 0;
    line-height: 1.5;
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

  .forgot ul {
    margin: 0.5rem 0 0 0;
    padding-left: 1.25rem;
  }

  .forgot li + li {
    margin-top: 0.25rem;
  }

  .forgot code {
    font-size: var(--font-tiny);
    overflow-wrap: anywhere;
  }

  .modal-actions {
    display: flex;
    gap: 0.75rem;
    justify-content: flex-end;
    width: 100%;
  }

  /* .btn-primary, .btn-secondary and .spin are defined globally in app.css */
</style>
