<script lang="ts">
  import Icon from '@iconify/svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import FingerprintIcon from '$lib/components/FingerprintIcon.svelte';
  import Modal from '$lib/components/shared/Modal.svelte';
  import IconPickerModal from '$lib/components/admin/IconPickerModal.svelte';
  import {
    CATEGORY_LIST, createFingerprint, updateFingerprint, uploadIcon, deleteIcon,
    type Fingerprint, type FingerprintInput,
  } from '$lib/utils/api';
  import { dataUrlToFile, uploadableIconFile, invalidateKnown, SITE_ICON_UNUSABLE } from '$lib/settings/addIconSeed';

  interface Props {
    open: boolean;
    /** Values to start from (a row to edit, or a prefilled new one). */
    seed: Partial<FingerprintInput> | null;
    /** True when seed is an existing fingerprint: the hash is fixed and Save sends a PATCH. */
    editing?: boolean;
    onSaved: (f: Fingerprint) => void;
    onClose?: () => void;
    /** The scan's favicon (a data URL): offers "Use this site's icon", uploaded on Save. */
    faviconDataUrl?: string;
    /** Where the scan saw it (host:port), shown for context. */
    hint?: string;
    /** The dialog's title, instead of Add/Edit fingerprint. */
    title?: string;
    /** One line under the title saying what saving does. */
    intro?: string;
  }

  let { open, seed, editing = false, onSaved, onClose, faviconDataUrl = '', hint = '', title = '', intro = '' }: Props = $props();

  // svelte-ignore state_referenced_locally
  let hashText = $state(seed?.hash !== undefined ? String(seed.hash) : '');
  // svelte-ignore state_referenced_locally
  let name = $state(seed?.name ?? '');
  // svelte-ignore state_referenced_locally
  let category = $state(seed?.category ?? 'other');
  // svelte-ignore state_referenced_locally
  let icon = $state(seed?.icon ?? '');
  let saving = $state(false);
  let saveError = $state('');
  let showPicker = $state(false);
  let useSiteIcon = $state(false);
  // An icon uploaded by a save that then failed: reused on retry, deleted when the save fails.
  let uploadedId = $state('');
  let siteFile = $state<File | null>(null);
  let siteIconProblem = $state('');
  $effect(() => {
    siteFile = null; siteIconProblem = '';
    if (!faviconDataUrl) return;
    const url = faviconDataUrl;
    (async () => {
      try {
        const f = await uploadableIconFile(dataUrlToFile(url, 'fingerprint'));
        if (url === faviconDataUrl) siteFile = f;
      } catch (e) {
        if (url === faviconDataUrl) { siteIconProblem = e instanceof Error ? e.message : SITE_ICON_UNUSABLE; useSiteIcon = false; }
      }
    })();
  });

  const HASH_REFUSAL = "That isn't an icon number HOPS can use. Copy it again from Discovery › Diagnostics.";

  function parseHash(text: string): number | null {
    const t = text.trim();
    if (!/^-?\d+$/.test(t)) return null;
    const n = Number(t);
    return Number.isInteger(n) && n >= -2147483648 && n <= 2147483647 ? n : null;
  }

  async function save() {
    saveError = '';
    const hash = parseHash(hashText);
    if (hash === null) { saveError = HASH_REFUSAL; return; }
    const trimmed = name.trim();
    if (!trimmed) { saveError = 'Give the fingerprint a name'; return; }
    saving = true;
    try {
      let chosenIcon = icon.trim();
      if (useSiteIcon && siteFile) {
        // An upload failure blocks the save: the entry is never stored without the icon asked for.
        if (!uploadedId) {
          try {
            const up = await uploadIcon(siteFile, { categoryId: 'uploads', name: trimmed });
            uploadedId = String(up.id).toLowerCase();
          } catch (e) {
            saveError = `The site's icon was not uploaded, so nothing was saved: ${e instanceof Error ? e.message : 'upload failed'}`;
            return;
          }
        }
        chosenIcon = uploadedId;
      }
      // An edit sends only what changed, so the server's own message about a stored icon that is
      // no longer known stays reachable when the icon is not being touched.
      const patch: { name?: string; category?: string; icon?: string } = {};
      if (trimmed !== (seed?.name ?? '')) patch.name = trimmed;
      if (category !== (seed?.category ?? 'other')) patch.category = category;
      if (chosenIcon !== (seed?.icon ?? '')) patch.icon = chosenIcon;
      const saved = editing
        ? await updateFingerprint(hash, patch)
        : await createFingerprint({ hash, name: trimmed, category, icon: chosenIcon });
      invalidateKnown(hash);
      onSaved(saved);
    } catch (e) {
      // The server's refusal (validation, "already known as X", limit full) stays inline, form open.
      saveError = e instanceof Error ? e.message : 'The fingerprint was not saved';
      if (uploadedId) {
        // Do not leave the just-uploaded icon behind; if it cannot be removed, say where it is.
        try {
          await deleteIcon(uploadedId);
          uploadedId = '';
        } catch {
          saveError += ' The icon was added to Icons › Uploads.';
        }
      }
    } finally {
      saving = false;
    }
  }

  function close() { onClose?.(); }
  function beforeClose(): boolean {
    if (showPicker) { showPicker = false; return false; }
    return true;
  }
</script>

{#if open}
  <Modal id="fingerprint-modal" title={title || (editing ? 'Edit fingerprint' : 'Add fingerprint')} titleIcon="mdi:fingerprint" onClose={close} onBeforeClose={beforeClose} maxWidth="520px">
    <div class="form">
      {#if intro}<p class="intro">{intro}</p>{/if}
      <div class="row">
        <label for="fp-hash">Icon number <span class="req">*</span></label>
        <input id="fp-hash" type="text" inputmode="numeric" bind:value={hashText} readonly={editing} placeholder="-1338575550" />
        <p class="hint">The site icon's number, from Discovery › Diagnostics (shown on each row).{#if hint} Seen at {hint}.{/if}</p>
      </div>
      <div class="row">
        <label for="fp-name">Name <span class="req">*</span></label>
        <input id="fp-name" type="text" bind:value={name} placeholder="e.g. Pi-hole" />
      </div>
      <div class="row">
        <label for="fp-cat">Category</label>
        <select id="fp-cat" bind:value={category}>
          {#each CATEGORY_LIST as c (c.slug)}
            <option value={c.slug}>{c.label}</option>
          {/each}
        </select>
      </div>
      <div class="row">
        <label for="fp-icon">Icon</label>
        <div class="icon-row">
          <button type="button" class="icon-pick" aria-label="Choose icon" onclick={() => (showPicker = true)}>
            <FingerprintIcon {icon} />
          </button>
          <input id="fp-icon" type="text" bind:value={icon} disabled={useSiteIcon} placeholder="Pick one, or type a name such as pi-hole or mdi:dns" />
        </div>
        {#if faviconDataUrl && siteIconProblem}
          <p class="hint">{siteIconProblem}</p>
        {:else if faviconDataUrl && siteFile}
          <label class="site-icon">
            <input type="checkbox" bind:checked={useSiteIcon} />
            <img src={faviconDataUrl} alt="" width="20" height="20" />
            <span>Use this site's icon</span>
          </label>
        {/if}
      </div>
      {#if saveError}
        <div class="error" role="alert">{saveError}</div>
      {/if}
    </div>
    {#snippet footer()}
      <div class="footer">
        <ActionButton action="cancel" onclick={close} disabled={saving} />
        <ActionButton action={editing ? 'save' : 'create'} onclick={save} busy={saving} />
      </div>
    {/snippet}
  </Modal>
{/if}

{#if open && showPicker}
  <IconPickerModal
    currentIcon={icon}
    onSelect={(sel) => { icon = (sel.imageUrl ? sel.id : '') || sel.icon || sel.id || ''; showPicker = false; }}
    onCancel={() => (showPicker = false)}
  />
{/if}

<style>
  .form { display: flex; flex-direction: column; gap: 1rem; }
  .row { display: flex; flex-direction: column; gap: 0.3rem; }
  label { font-weight: 500; font-size: 0.9rem; color: var(--text-primary); }
  .req { color: var(--color-error, #b00); }
  input[type="text"], select {
    width: 100%; box-sizing: border-box;
    background: var(--bg-tertiary); color: var(--text-primary);
    border: 1px solid var(--border); border-radius: 0.4rem;
    padding: 0.45rem 0.6rem; font-size: 0.92rem; font-family: inherit;
  }
  input[readonly] { opacity: 0.7; }
  .hint { margin: 0; font-size: 0.82rem; color: var(--text-secondary); }
  .intro { margin: 0; font-size: 0.9rem; color: var(--text-secondary); }
  .icon-row { display: flex; gap: 0.5rem; align-items: center; }
  .icon-pick {
    flex: none; width: 2.4rem; height: 2.4rem; display: inline-flex; align-items: center; justify-content: center;
    background: var(--bg-tertiary); border: 1px solid var(--border); border-radius: 0.4rem; color: var(--text-primary); cursor: pointer;
  }
  .error { background: var(--bg-tertiary); border: 1px solid var(--color-error, #b00); border-radius: var(--radius-md); padding: 0.6rem 0.8rem; font-size: 0.9rem; }
  .site-icon { display: flex; align-items: center; gap: 0.5rem; font-weight: 400; cursor: pointer; }
  .footer { display: flex; gap: 0.5rem; justify-content: flex-end; }
</style>
