<script lang="ts">
  /**
   * THE Restore question (Task 187, owner 2026-11-27: "I suggest a new password be asked for, and the password is
   * never stored in the backup file"). The confirm question's look (UI rulebook 32: a small Modal, the warning
   * icon, Cancel then Restore in the footer), with the new admin password asked for twice, as Change password asks
   * it (the same rules and messages), so the restored HOPS has it from its first moment. The "Also affected" line
   * reads as the other questions' does (readAlsoAffected). The computers paired with the HOPS helper go back too: said
   * unless HOPS says that none is paired (Task 9.64, owner 2027-01-01). Restore stays dimmed until both boxes are filled and match.
   */
  import Modal from '#lib/components/shared/Modal.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import PasswordField from '#lib/components/shared/PasswordField.svelte';
  import { validateNewPassword, validateMatch, NEW_PASSWORD_WORDS } from '#lib/utils/validation.ts';
  import { readAlsoAffected, CHECKING_TEXT } from '#lib/settings/alsoAffected.ts';
  import { getHelperComputers } from '#lib/utils/api.ts';
  import { onMount } from 'svelte';

  let {
    title,
    unchecked = false,
    onrestore,
    oncancel
  }: {
    /** "Restore the backup from 26 Nov 2026, 18:40?" */
    title: string;
    /** Made while HOPS couldn't check its database (Task 169): said before it is restored. */
    unchecked?: boolean;
    onrestore: (password: string) => void;
    oncancel: () => void;
  } = $props();

  let password = $state('');
  let confirmPassword = $state('');
  let also = $state(CHECKING_TEXT);
  /** Whether a computer may be paired: until HOPS says that none is, and when it can't say. */
  let mayHaveComputers = $state(true);

  // THE new-password rule, shared with Change password (8 to 72 characters, fewer if it has accents or emoji: bcrypt's 72-byte limit).
  let passwordCheck = $derived(validateNewPassword(password));
  let matchCheck = $derived(validateMatch(password, confirmPassword, 'passwords'));
  let ready = $derived(!!password && !!confirmPassword && passwordCheck.valid && matchCheck.valid);

  onMount(() => {
    let open = true;
    void readAlsoAffected(undefined, undefined, true).then((line) => {
      if (open) also = line;
    });
    void getHelperComputers().then(
      (computers) => {
        if (open) mayHaveComputers = computers.length > 0;
      },
      () => {
        if (open) mayHaveComputers = true; // couldn't tell: the line stays
      }
    );
    return () => {
      open = false;
    };
  });

  // What is wrong with what was typed. An empty box shows nothing: Restore is off then, and says why.
  const passwordProblem = $derived(password && !passwordCheck.valid ? (passwordCheck.message ?? '') : '');
  const confirmProblem = $derived(confirmPassword && !matchCheck.valid ? (matchCheck.message ?? '') : '');

  function submit(e: Event) {
    e.preventDefault();
    if (ready) onrestore(password);
  }
</script>

<Modal id="restore-backup" {title} titleIcon="mdi:alert-outline" size="small" onClose={oncancel} contentClass="confirm-dialog confirm-warning" initialFocus="#restore-new-password">
  <form id="restore-backup-form" class="dialog-form" onsubmit={submit} novalidate>
    <p>
      Every dashboard and setting goes back to how it was in this backup, but HOPS stays at the address it has now: Port HOPS answers on
      and Listen on (Settings › Global settings) don't change. Icons and backgrounds you added since stay in your lists on
      Settings › Icons and Settings › Backgrounds, and the list of backups and their pins stays as it is.
      {#if mayHaveComputers}
        The computers in Settings › HOPS helpers go back to how they were in this backup too. One you added since has to be added again.
      {/if}
      HOPS first makes a safety backup of how things are now, then restarts. Everyone is signed out.
    </p>
    {#if unchecked}
      <p>
        This backup was made while HOPS couldn't check its database, so it may hold the same damage; HOPS checks it before restoring and
        refuses it if it is damaged.
      </p>
    {/if}
    <p>A backup never holds the admin password, so choose the password to sign in with afterwards.</p>
    <div class="form-group">
      <label for="restore-new-password">New admin password</label>
      <PasswordField
        id="restore-new-password"
        bind:value={password}
        required
        autocomplete="new-password"
        describedby="restore-password-rules"
        invalid={!!passwordProblem}
      />
      <span class="hint" id="restore-password-rules">{NEW_PASSWORD_WORDS}.</span>
      {#if passwordProblem}
        <span class="field-error">{passwordProblem}</span>
      {/if}
    </div>
    <div class="form-group">
      <label for="restore-confirm-password">Confirm new admin password</label>
      <PasswordField id="restore-confirm-password" bind:value={confirmPassword} required autocomplete="new-password" invalid={!!confirmProblem} />
      {#if confirmProblem}
        <span class="field-error">{confirmProblem}</span>
      {/if}
    </div>
    <p class="confirm-note" data-testid="restore-also-affected">{also}</p>
  </form>

  {#snippet footer()}
    <ActionButton action="cancel" onclick={oncancel} />
    <ActionButton action="restore" type="submit" form="restore-backup-form" disabled={!ready} title={ready ? undefined : 'Type the new admin password in New admin password and in Confirm new admin password first.'} />
  {/snippet}
</Modal>

<style>
  :global(.confirm-warning .modal-header h2 > svg) {
    color: var(--color-warning-text);
  }
</style>
