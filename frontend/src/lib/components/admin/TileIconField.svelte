<script lang="ts">
  /**
   * THE tile icon field: a preview with the icon's name, which opens the icon picker (IconEditModal:
   * the library, an Iconify name, an upload, the icon background), and No icon beside it. Used by the
   * tile dialog and by Add to HOPS, so a tile's icon is chosen the same way everywhere.
   */
  import { iconSrc } from '$lib/utils/packagedIcon';
  import Icon from '@iconify/svelte';
  import ColoredIcon from '../ColoredIcon.svelte';
  import IconEditModal from './IconEditModal.svelte';
  import NoIconButton from '../editor/NoIconButton.svelte';
  import { iconLibrary, ensureIconLibrary } from '$lib/icons/iconLibrary';
  import { iconUrlSummary } from '$lib/icons/iconManage';

  interface Props {
    icon?: string;
    iconUrl?: string;
    iconBgColor?: string;
    /** The tile is drawn as text only (no icon). */
    noIcon?: boolean;
    /** A note: no icon is simply no icon (never "text only"), and No icon shows only when it has one. */
    isNote?: boolean;
    /** The tile's name: an upload's name when its file name gives none. */
    ownerName?: string;
    /** The icon picker is open (the dialog's Escape closes it first). */
    open?: boolean;
    /** The icon is the page's own (found by the lookup or a scan), saved to the icon library when the tile is made. */
    foundCandidate?: boolean;
  }

  let {
    icon = $bindable(),
    iconUrl = $bindable(),
    iconBgColor = $bindable(),
    noIcon = $bindable(),
    isNote = false,
    ownerName = '',
    open = $bindable(false),
    foundCandidate = false
  }: Props = $props();

  // An image's summary names it from the icon library ("Uploaded icon: <name>").
  $effect(() => {
    if (iconUrl) void ensureIconLibrary();
  });

  const textOnlyChosen = $derived(!isNote && noIcon === true);
  function chooseNoIcon() {
    icon = '';
    iconUrl = undefined;
    if (!isNote) noIcon = true;
  }
</script>

<div class="icon-row">
  <button type="button" class="icon-summary" onclick={() => (open = true)}>
    <span class="icon-preview-tile"
          class:has-bg={iconBgColor && !textOnlyChosen}
          class:no-icon={textOnlyChosen}
          style:background-color={textOnlyChosen ? undefined : iconBgColor}>
      {#if textOnlyChosen}
        <!-- nothing: the tile is text only -->
      {:else if iconUrl}
        <img src={iconSrc(iconUrl)} alt="" data-testid="icon-summary-image" />
      {:else if icon}
        <ColoredIcon {icon} width="32" />
      {:else}
        <ColoredIcon icon="mdi:application-outline" width="32" />
      {/if}
    </span>
    <span class="icon-summary-text" data-testid="icon-summary-text">
      {#if textOnlyChosen}
        No icon (name and description only)
      {:else if iconUrl && foundCandidate}
        The page's own icon
      {:else if iconUrl}
        {iconUrlSummary(iconUrl, $iconLibrary)}
      {:else if icon}
        <code>{icon}</code>
      {:else if isNote}
        No icon
      {:else}
        Default icon
      {/if}
    </span>
    <span class="edit-cta">
      <Icon icon="mdi:pencil" width="16" />
      {textOnlyChosen ? 'Choose an icon' : 'Edit icon'}
    </span>
  </button>
  {#if !textOnlyChosen && (!isNote || icon || iconUrl)}
    <NoIconButton onclick={chooseNoIcon} />
  {/if}
</div>

{#if foundCandidate && iconUrl && !(noIcon && !isNote)}
  <small class="found-note" data-testid="found-icon-note">Added to Settings › Icons › Found on your network when the tile is made, and the tile uses it from there.</small>
{/if}

{#if open}
  <IconEditModal
    {ownerName}
    {icon}
    {iconUrl}
    {iconBgColor}
    onIconChange={(v) => { icon = v ?? ''; if (v) noIcon = undefined; }}
    onIconUrlChange={(v) => { iconUrl = v; if (v) noIcon = undefined; }}
    onIconBgColorChange={(v) => (iconBgColor = v)}
    onClose={() => (open = false)}
  />
{/if}

<style>
  .found-note {
    display: block;
    margin-top: 0.35rem;
    color: var(--text-secondary);
    font-size: 0.8rem;
  }

  /* Compact "Edit icon" summary row — clickable button that opens the
     icon sub-modal. Shows a preview + the current icon name / "Custom
     uploaded" / "No icon". */
  .icon-row {
    display: flex;
    gap: 0.5rem;
    align-items: stretch;
  }
  .icon-row .icon-summary {
    flex: 1 1 auto;
    min-width: 0;
  }
  .icon-preview-tile.no-icon {
    border: 1px dashed var(--border);
  }
  .icon-summary {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    width: 100%;
    padding: 0.6rem 0.85rem;
    border: 1px solid var(--border);
    border-radius: 0.5rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
    cursor: pointer;
    text-align: left;
    transition: border-color 0.15s, background 0.15s;
  }

  .icon-summary:hover {
    border-color: var(--accent);
    background: var(--bg-tertiary);
  }

  .icon-preview-tile {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 2.5rem;
    height: 2.5rem;
    border-radius: 0.4rem;
    color: var(--accent-text);
    flex-shrink: 0;
  }

  .icon-preview-tile.has-bg {
    padding: 0.25rem;
  }

  .icon-preview-tile img {
    width: 100%;
    height: 100%;
    object-fit: contain;
  }

  .icon-summary-text {
    flex: 1;
    color: var(--text-secondary);
    font-size: 0.875rem;
  }

  .icon-summary-text code {
    font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
    font-size: 0.85em;
    color: var(--text-primary);
  }

  .edit-cta {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    color: var(--accent-text);
    font-size: 0.875rem;
    font-weight: 500;
  }
</style>
