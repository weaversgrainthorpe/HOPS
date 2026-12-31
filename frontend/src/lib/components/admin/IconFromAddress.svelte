<script lang="ts">
  import { MAX_NAME_CHARS } from '#lib/generated/limits.ts';
  import { pictureAddressProblem } from '#lib/utils/tileUrl.ts';
  import { errorReason } from '#lib/utils/errors.ts';
  /**
   * THE "From address" form for pictures, shared by Settings › Icons and the icon picker (`kind`
   * 'icon') and by Settings › Backgrounds and the background picker ('background'): paste a picture's
   * web address, Preview (the HOPS server fetches it once and runs an upload's checks), then Add (it
   * is copied into Your icons, tagged From an address, or into Your backgrounds, always in the built-in
   * Uploads category (Task 95: you move it with its Edit… afterwards); the
   * same picture twice is one). A tile or background then uses HOPS's own copy, never the web
   * address, so it works with no internet. Every refusal is shown under the form in the server's
   * words: what happened and what to do next.
   *
   * The previewed picture, before it is added, has THE bigger view on hover (PreviewThumb, Task 123),
   * as it will once added: an icon at the icon size, a background at the Backgrounds list's width and
   * its own proportions; a picture that can't be shown has the unavailable mark, in both.
   */
  import { onDestroy } from 'svelte';
  import Icon from '@iconify/svelte';
  import Button from '#lib/components/shared/Button.svelte';
  import ActionButton from '#lib/components/shared/ActionButton.svelte';
  import { previewIconFromAddress, previewBackgroundFromAddress, addPictureFromAddress } from '#lib/utils/api.ts';
  import type { PictureAdded } from '#lib/generated/wire.ts';
  import { toast } from '#lib/stores/toast.ts';
  import { nameFromAddress, nameProblem } from '#lib/icons/iconManage.ts';
  import { BACKGROUND_PREVIEW_SIZE } from '#lib/backgrounds/backgroundManage.ts';
  import PreviewThumb from '#lib/components/shared/PreviewThumb.svelte';

  interface Props {
    /** The picture is one of yours now (or was already: `reused`, and `notice` names the one HOPS used). */
    onAdded: (added: PictureAdded) => void;
    onCancel?: () => void;
    /** The Add button's words (the pickers: "Add and use"). */
    addLabel?: string;
    /** What the picture becomes: one of Your icons (default) or one of Your backgrounds. */
    kind?: 'icon' | 'background';
    /** Out: Add is on its way (the picker that holds the form can't be closed then). */
    adding?: boolean;
  }

  let { onAdded, onCancel, addLabel = 'Add', kind = 'icon', adding = $bindable(false) }: Props = $props();
  const isIcon = $derived(kind === 'icon');

  let address = $state('');
  let name = $state('');
  /** The name HOPS last filled in from an address. */
  let filledName = '';
  let preview = $state<{ dataUrl: string; address: string } | null>(null);
  let error = $state('');
  let busy = $state<'preview' | 'add' | null>(null);
  // The previewed picture couldn't be shown, and its proportions once it is (a background's bigger view).
  let broken = $state(false);
  let aspect = $state<number | null>(null);
  const unavailable = $derived(isIcon ? 'Icon unavailable' : 'Background unavailable');

  function pictureLoaded(e: Event) {
    const img = e.currentTarget as HTMLImageElement;
    if (img.naturalWidth > 0 && img.naturalHeight > 0) aspect = img.naturalWidth / img.naturalHeight;
  }

  const errText = (e: unknown) => errorReason(e);

  async function doPreview() {
    const a = address.trim();
    error = '';
    preview = null;
    broken = false;
    aspect = null;
    const bad = pictureAddressProblem(a, isIcon ? 'icon' : 'background');
    if (bad) {
      error = `${bad}.`;
      return;
    }
    busy = 'preview';
    try {
      const r = isIcon ? await previewIconFromAddress(a) : await previewBackgroundFromAddress(a);
      preview = { dataUrl: r.dataUrl, address: a };
      // The name HOPS filled in for an earlier address goes with it; one the admin typed stays.
      if (!name.trim() || name === filledName) name = filledName = nameFromAddress(a);
    } catch (e) {
      error = errText(e);
    } finally {
      busy = null;
    }
  }

  // The form has gone while Add was on its way (its dialog closed): a failure is said in a toast that stays.
  let gone = false;
  onDestroy(() => (gone = true));

  async function doAdd() {
    if (!preview) return;
    const problem = nameProblem(name, isIcon ? 'icon' : 'background');
    if (problem) {
      error = problem;
      return;
    }
    error = '';
    busy = 'add';
    adding = true;
    try {
      const saved = await addPictureFromAddress(kind, preview.dataUrl, name.trim());
      address = '';
      name = '';
      preview = null;
      onAdded(saved);
    } catch (e) {
      error = `Couldn't add the ${isIcon ? 'icon' : 'background'}: ${errText(e)}`;
      if (gone) toast.error(error, 0);
    } finally {
      busy = null;
      adding = false;
    }
  }
</script>

<div class="from-address" data-testid={isIcon ? 'icon-from-address' : 'background-from-address'}>
  <form class="row" novalidate onsubmit={(e) => { e.preventDefault(); void doPreview(); }}>
    <label class="field grow">
      <span>{isIcon ? 'Icon' : 'Background'}'s web address</span>
      <input
        type="url"
        bind:value={address}
        oninput={() => { preview = null; error = ''; }}
        placeholder={isIcon ? "https://example.com/logo.png" : "https://example.com/photo.jpg"}
        autocomplete="off"
        spellcheck="false"
      />
    </label>
    <Button type="submit" variant="secondary" loading={busy === 'preview'} disabled={busy !== null || !address.trim()}>Preview</Button>
  </form>
  {#if preview}
    <form class="row" onsubmit={(e) => { e.preventDefault(); void doAdd(); }}>
      <span class="thumb">
        {#snippet pic(px: number)}
          {#if broken}
            <span class="unavailable" role="img" aria-label={unavailable} title={unavailable}><Icon icon="mdi:image-off-outline" width={px > 100 ? 48 : 22} /></span>
          {:else}
            <img src={preview!.dataUrl} alt="" decoding="async" style:width={isIcon ? `${px}px` : undefined} style:height={isIcon ? `${px}px` : undefined} onload={pictureLoaded} onerror={() => (broken = true)} />
          {/if}
        {/snippet}
        <PreviewThumb
          name={name.trim() || nameFromAddress(preview.address)}
          source="From address, not added yet"
          picture={pic}
          size={40}
          shape={isIcon ? 'icon' : 'picture'}
          largeSize={isIcon ? undefined : BACKGROUND_PREVIEW_SIZE}
          {aspect}
        />
      </span>
      <label class="field grow">
        <span>Name</span>
        <input type="text" bind:value={name} maxlength={MAX_NAME_CHARS} autocomplete="off" />
      </label>
      <Button type="submit" loading={busy === 'add'} disabled={busy !== null}>{addLabel}</Button>
    </form>
  {/if}
  {#if error}<p class="field-error" role="alert">{error}</p>{/if}
  <small class="hint">
    {#if isIcon}
      Copy an icon's address in your browser (right-click the icon › Copy image address) and paste it here. HOPS
      fetches it once and keeps its own copy in Your icons, tagged From an address,
      so the tile never links to the web address.
    {:else}
      Copy a background's address in your browser (right-click the background › Copy image address) and paste it here. HOPS
      fetches it once and keeps its own copy in Your backgrounds, so it shows with no internet and never links to the web
      address.
    {/if}
  </small>
  {#if onCancel}
    <div class="actions"><ActionButton action="cancel" onclick={onCancel} disabled={busy === 'add'} /></div>
  {/if}
</div>

<style>
  .from-address {
    display: flex;
    flex-direction: column;
    gap: 0.6rem;
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: flex-end;
    gap: 0.6rem;
  }

  /* THE field label look (rulebook 19: 1rem, bold, the page's text colour, from app.css), as the
     "Add a category" Name + Add row (CategoryAddForm), so the two rows look the same (Task 85 fix round 1). */
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }

  .field.grow {
    flex: 1 1 14rem;
  }

  .field input {
    min-width: 0;
  }

  .thumb {
    width: 48px;
    height: 48px;
    display: flex;
    align-items: center;
    justify-content: center;
    border-radius: 0.4rem;
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
  }

  /* The small picture (the bigger view in PreviewThumb's popover has its own size). */
  .thumb :global([data-preview-thumb] img) {
    max-width: 40px;
    max-height: 40px;
    object-fit: contain;
  }

  .unavailable {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-secondary);
  }

  .actions {
    display: flex;
    justify-content: flex-end;
  }
</style>
