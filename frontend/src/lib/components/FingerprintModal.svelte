<script lang="ts">
  import { errorReason } from '$lib/utils/errors';
  import { UPLOADS_PLACE } from '$lib/icons/iconManage';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Modal from '$lib/components/shared/Modal.svelte';
  import TileIconField from '$lib/components/admin/TileIconField.svelte';
  import { joinOneIcon, splitOneIcon } from '$lib/icons/oneIcon';
  import {
    createFingerprint, updateFingerprint, uploadIcon, deleteIcon,
    type Fingerprint, type SiteIconAnswer,
  } from '$lib/utils/api';
  import Icon from '@iconify/svelte';
  import SiteIconPicture from '$lib/components/admin/SiteIconPicture.svelte';
  import SiteIconFromAddress from '$lib/components/admin/SiteIconFromAddress.svelte';
  import { fingerprintSiteIconUrl, SITE_ICON_USED_ROOT } from '$lib/settings/siteIcon';
  import DiscoveryCategoryField from '$lib/components/admin/DiscoveryCategoryField.svelte';
  import { dataUrlToFile, uploadableIconFile, invalidateKnown, knownLink, SITE_ICON_UNUSABLE } from '$lib/settings/addIconSeed';

  interface Props {
    open: boolean;
    /** Values to start from (a row to edit, or a prefilled new one from a scan's row). */
    seed: Partial<Fingerprint> | null;
    /** True when seed is an existing fingerprint: its site icon is fixed and Save sends a PATCH. */
    editing?: boolean;
    onSaved: (f: Fingerprint) => void;
    onClose?: () => void;
    /** The scan's picture of the site icon (Recognise this icon…): shown, and offered as "Use this site's icon". */
    faviconDataUrl?: string;
    /** Where the scan saw it (host:port), shown for context. */
    hint?: string;
    /** The dialog's title, instead of Add/Edit fingerprint. */
    title?: string;
    /** One line under the title saying what saving does. */
    intro?: string;
  }

  let { open, seed, editing = false, onSaved, onClose, faviconDataUrl = '', hint = '', title = '', intro = '' }: Props = $props();

  /**
   * The site icon this fingerprint recognises. Its key (the number) is internal: it comes from the row
   * being edited, the scan's row (Recognise this icon…) or Get icon, and is never shown or typed.
   */
  // dataUrl: a picture just got (Get icon, a scan's row), offered as "Use this site's icon"; src: what shows
  // (an edit shows the stored picture by its admin-only address).
  type SiteIcon = { hash: number; dataUrl: string; src: string; known?: SiteIconAnswer['known']; warning?: string; usedRoot?: boolean };
  // svelte-ignore state_referenced_locally
  let got = $state<SiteIcon | null>(
    typeof seed?.hash === 'number'
      ? editing
        ? { hash: seed.hash, dataUrl: '', src: seed.hasSiteIcon ? fingerprintSiteIconUrl(seed.hash) : '' }
        : { hash: seed.hash, dataUrl: faviconDataUrl, src: faviconDataUrl }
      : null
  );
  // Add fingerprint asks for the site's address; an edit and Recognise this icon… already have the icon.
  // svelte-ignore state_referenced_locally
  const byAddress = !editing && typeof seed?.hash !== 'number';
  // svelte-ignore state_referenced_locally
  let name = $state(seed?.name ?? '');
  // svelte-ignore state_referenced_locally
  let category = $state(seed?.category ?? 'other');
  // The icon, in the icon editor's two fields (one string on the server: $lib/icons/oneIcon).
  // svelte-ignore state_referenced_locally
  const startIcon = splitOneIcon(seed?.icon);
  let icon = $state<string | undefined>(startIcon.icon);
  let iconUrl = $state<string | undefined>(startIcon.iconUrl);
  let saving = $state(false);
  let saveError = $state('');
  let showPicker = $state(false);  // the icon editor is open
  let useSiteIcon = $state(false);
  // An icon uploaded by a save that then failed: reused on retry, deleted when the save fails.
  let uploadedId = $state('');
  let uploadedUrl = $state('');
  let siteFile = $state<File | null>(null);
  let siteIconProblem = $state('');
  // The picture offered as "Use this site's icon" (not when editing: the fingerprint's icon is chosen with Icon).
  const offered = $derived(!editing && got ? got.dataUrl : '');
  $effect(() => {
    siteFile = null; siteIconProblem = '';
    if (!offered) { useSiteIcon = false; return; }
    const url = offered;
    (async () => {
      try {
        const f = await uploadableIconFile(dataUrlToFile(url, 'fingerprint'));
        if (url === offered) siteFile = f;
      } catch (e) {
        if (url === offered) { siteIconProblem = e instanceof Error ? e.message : SITE_ICON_UNUSABLE; useSiteIcon = false; }
      }
    })();
  });

  function found(a: SiteIconAnswer & { hash: number }) {
    saveError = '';
    got = { hash: a.hash, dataUrl: a.dataUrl ?? '', src: a.dataUrl ?? '', known: a.known, warning: a.warning, usedRoot: a.usedRoot };
  }

  async function save() {
    saveError = '';
    if (!got) { saveError = "Get the site's icon first: enter the site's address and click Get icon."; return; }
    if (got.known) { saveError = `This site icon is already recognised as "${got.known.name}".`; return; }
    const hash = got.hash;
    const trimmed = name.trim();
    if (!trimmed) { saveError = 'Give the fingerprint a name'; return; }
    saving = true;
    try {
      let chosenIcon = joinOneIcon(icon, iconUrl, seed?.icon);
      if (useSiteIcon && siteFile) {
        // An upload failure blocks the save: the entry is never stored without the icon asked for.
        if (!uploadedId) {
          try {
            const up = await uploadIcon(siteFile, { categoryId: 'uploads', name: trimmed });
            uploadedId = String(up.id);
            uploadedUrl = up.url;
          } catch (e) {
            saveError = `The site's icon was not uploaded, so nothing was saved: ${errorReason(e)}`;
            return;
          }
        }
        // Stored as the picture's address, as the icon editor gives an uploaded icon.
        chosenIcon = uploadedUrl;
      }
      // An edit sends only what changed, so the server's own message about a stored icon that is
      // no longer known stays reachable when the icon is not being touched.
      const patch: { name?: string; category?: string; icon?: string } = {};
      if (trimmed !== (seed?.name ?? '')) patch.name = trimmed;
      if (category !== (seed?.category ?? 'other')) patch.category = category;
      if (chosenIcon !== (seed?.icon ?? '')) patch.icon = chosenIcon;
      const saved = editing
        ? await updateFingerprint(hash, patch)
        : await createFingerprint({ hash, name: trimmed, category, icon: chosenIcon, ...(got.dataUrl ? { siteIcon: got.dataUrl } : {}) });
      invalidateKnown(hash);
      onSaved(saved);
    } catch (e) {
      // The server's refusal (validation, "already recognised as X", limit full) stays inline, form open.
      saveError = e instanceof Error ? e.message : 'The fingerprint was not saved';
      if (uploadedId) {
        // Do not leave the just-uploaded icon behind; if it cannot be removed, say where it is.
        try {
          await deleteIcon(uploadedId);
          uploadedId = '';
          uploadedUrl = '';
        } catch {
          saveError += ` The icon stays in ${UPLOADS_PLACE}.`;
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
  <Modal id="fingerprint-modal" title={title || (editing ? 'Edit fingerprint' : 'Add fingerprint')} titleIcon="mdi:fingerprint" onClose={close} onBeforeClose={beforeClose} size="medium">
    <div class="form">
      {#if intro}<p class="intro">{intro}</p>{/if}
      <div class="row">
        <span class="label-text">Site icon{#if byAddress} <span class="req">*</span>{/if}</span>
        {#if byAddress}
          <SiteIconFromAddress id="fp-address" onFound={found} onChange={() => (got = null)} />
        {/if}
        {#if got}
          <div class="site-icon" data-testid="fp-site-icon">
            <span class="thumb"><SiteIconPicture src={got.src} fallback={editing ? (seed?.icon ?? '') : ''} size={32} /></span>
            {#if got.known}
              <a class="known" href={knownLink(got.hash, got.known.source)} onclick={close}>
                <Icon icon="mdi:check-circle-outline" width="16" />
                <span>Already recognised as "{got.known.name}"</span>
              </a>
            {:else if editing}
              <p class="hint">HOPS recognises the site by this icon. To recognise another icon, add a new fingerprint.</p>
            {:else}
              <p class="hint">HOPS will recognise the site by this icon.{#if hint} Seen at {hint}.{/if}</p>
            {/if}
          </div>
          {#if got.usedRoot && !got.known}<p class="hint" data-testid="fp-used-root">{SITE_ICON_USED_ROOT}</p>{/if}
          {#if got.warning}<p class="field-error" role="alert">{got.warning}</p>{/if}
        {/if}
      </div>
      <div class="row">
        <label for="fp-name">Name <span class="req">*</span></label>
        <input id="fp-name" type="text" bind:value={name} placeholder="e.g. Pi-hole" />
      </div>
      <div class="row">
        <label for="fp-cat">Category</label>
        <DiscoveryCategoryField id="fp-cat" bind:value={category} manageLink />
      </div>
      <div class="row">
        <span class="label-text">Icon</span>
        <!-- THE icon field: Edit icon opens the one icon editor (a fingerprint stores one icon, no background colour). -->
        <TileIconField bind:icon bind:iconUrl bind:open={showPicker} emptyIsNoIcon background={false} ownerName={name} disabled={useSiteIcon} />
        {#if offered && siteIconProblem}
          <p class="hint">{siteIconProblem}</p>
        {:else if offered && siteFile}
          <label class="use-site-icon">
            <input type="checkbox" bind:checked={useSiteIcon} />
            <img src={offered} alt="" width="20" height="20" />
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
        <ActionButton action={editing ? 'save' : 'create'} onclick={save} busy={saving} disabled={!editing && !!got?.known} />
      </div>
    {/snippet}
  </Modal>
{/if}


<style>
  .form { display: flex; flex-direction: column; gap: 1rem; }
  .row { display: flex; flex-direction: column; gap: 0.3rem; }
  .req { color: var(--color-error-text); }
  input[type="text"] {
    width: 100%; box-sizing: border-box;
  }
  .hint { margin: 0; }
  .intro { margin: 0; font-size: var(--font-small); color: var(--text-secondary); }
  .error { background: var(--bg-tertiary); border: 1px solid var(--color-error); border-radius: var(--radius-md); padding: 0.6rem 0.8rem; font-size: var(--font-small); }
  .use-site-icon { display: flex; align-items: center; gap: 0.5rem; font-weight: 400; cursor: pointer; }
  .site-icon { display: flex; align-items: center; gap: 0.75rem; flex-wrap: wrap; }
  .site-icon .hint { flex: 1 1 12rem; }
  /* The picture's frame: the "From address" preview's (IconFromAddress .thumb). */
  .thumb { width: 48px; height: 48px; display: flex; align-items: center; justify-content: center; border-radius: 0.4rem; background: var(--bg-tertiary); border: 1px solid var(--border); flex: none; }
  .known { display: inline-flex; align-items: center; gap: 0.3rem; font-size: var(--font-small); }
  .footer { display: flex; gap: 0.5rem; justify-content: flex-end; }
</style>
