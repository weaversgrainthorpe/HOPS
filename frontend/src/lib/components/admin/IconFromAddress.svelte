<script lang="ts">
  /**
   * THE "From address" form, shared by the icon picker (tile, folder and tab dialogs, Add to HOPS) and
   * Settings › Icons: paste a picture's web address, Preview (the HOPS server fetches it once and runs
   * an upload's checks), then Add (it is saved into Your icons, tagged From an address; the
   * same picture twice is one icon). A tile then uses HOPS's own copy, never the web address.
   * Every refusal is shown under the form in the server's words: what happened and what to do next.
   */
  import Icon from '@iconify/svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { previewIconFromAddress, addIconFromAddress } from '$lib/utils/api';
  import { loadIconLibrary } from '$lib/icons/iconLibrary';
  import { nameFromAddress, nameProblem } from '$lib/icons/iconManage';

  interface Props {
    /** The picture is in the icon library (the library is already reloaded). */
    onAdded: (icon: { id: string; url: string; name: string; created: boolean }) => void;
    onCancel?: () => void;
    /** The Add button's words (the picker: "Add and use"). */
    addLabel?: string;
  }

  let { onAdded, onCancel, addLabel = 'Add' }: Props = $props();

  let address = $state('');
  let name = $state('');
  let preview = $state<{ dataUrl: string; address: string } | null>(null);
  let error = $state('');
  let busy = $state<'preview' | 'add' | null>(null);

  const errText = (e: unknown) => (e instanceof Error && e.message ? e.message : 'the request failed');

  async function doPreview() {
    const a = address.trim();
    error = '';
    preview = null;
    if (!/^https?:\/\/\S+$/i.test(a)) {
      error = "Paste the picture's whole web address, starting with http:// or https:// (for example https://example.com/logo.png).";
      return;
    }
    busy = 'preview';
    try {
      const r = await previewIconFromAddress(a);
      preview = { dataUrl: r.dataUrl, address: a };
      if (!name.trim()) name = nameFromAddress(a);
    } catch (e) {
      error = errText(e);
    } finally {
      busy = null;
    }
  }

  async function doAdd() {
    if (!preview) return;
    const problem = nameProblem(name, 'icon');
    if (problem) {
      error = problem;
      return;
    }
    error = '';
    busy = 'add';
    try {
      const saved = await addIconFromAddress(preview.dataUrl, name.trim());
      await loadIconLibrary();
      address = '';
      name = '';
      preview = null;
      onAdded(saved);
    } catch (e) {
      error = `Couldn't add the picture: ${errText(e)}`;
    } finally {
      busy = null;
    }
  }
</script>

<div class="from-address" data-testid="icon-from-address">
  <form class="row" novalidate onsubmit={(e) => { e.preventDefault(); void doPreview(); }}>
    <label class="field grow">
      <span>Picture's web address</span>
      <input
        type="url"
        bind:value={address}
        oninput={() => { preview = null; error = ''; }}
        placeholder="https://example.com/logo.png"
        autocomplete="off"
        spellcheck="false"
      />
    </label>
    <button type="submit" class="btn-secondary" disabled={busy !== null || !address.trim()}>
      {#if busy === 'preview'}<Icon icon="mdi:loading" width="16" class="spin" />{/if}
      Preview
    </button>
  </form>
  {#if preview}
    <form class="row" onsubmit={(e) => { e.preventDefault(); void doAdd(); }}>
      <span class="thumb"><img src={preview.dataUrl} alt="Preview" /></span>
      <label class="field grow">
        <span>Name</span>
        <input type="text" bind:value={name} maxlength="100" autocomplete="off" />
      </label>
      <button type="submit" class="btn-primary" disabled={busy !== null}>
        {#if busy === 'add'}<Icon icon="mdi:loading" width="16" class="spin" />{/if}
        {addLabel}
      </button>
    </form>
  {/if}
  {#if error}<p class="field-error" role="alert">{error}</p>{/if}
  <small class="hint">
    Copy a picture's address in your browser (right-click the picture › Copy image address) and paste it here. HOPS
    fetches it once and keeps its own copy in Your icons, tagged From an address, so the tile never links to the web
    address.
  </small>
  {#if onCancel}
    <div class="actions"><ActionButton action="cancel" onclick={onCancel} /></div>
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

  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    font-size: 0.85rem;
    color: var(--text-secondary);
  }

  .field.grow {
    flex: 1 1 14rem;
  }

  .field input {
    padding: 0.45rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-primary);
    color: var(--text-primary);
    font: inherit;
    font-size: 0.9rem;
    min-width: 0;
  }

  .row button {
    display: inline-flex;
    align-items: center;
    gap: 0.35rem;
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

  .thumb img {
    max-width: 40px;
    max-height: 40px;
    object-fit: contain;
  }

  .field-error {
    margin: 0;
    font-size: 0.875rem;
    color: var(--color-error-text);
  }

  .hint {
    color: var(--text-secondary);
    font-size: 0.75rem;
  }

  .actions {
    display: flex;
    justify-content: flex-end;
  }
</style>
