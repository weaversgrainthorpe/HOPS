<script lang="ts">
  import { maskUrlSecrets } from '$lib/utils/urlSecrets';
  /**
   * THE icon field: a preview with the icon's name, which opens the one icon editor (IconEditModal:
   * the icon library, an Iconify name, an upload, From address, the icon background), and No icon
   * beside it. Every place that sets an icon draws it, so an icon is chosen the same way everywhere:
   * the tile dialog, Add to HOPS, the folder and tab dialogs, detectors and the
   * categories of every kind (ruled by a grep guard, oneIconWay.test.ts). No icon is always a choice.
   */
  import { iconSrc, chosenIconOnError } from '$lib/utils/packagedIcon';
  import { themeBackdrop } from '$lib/stores/themeBackdrop';
  import { iconBackdrop } from '$lib/icons/iconVariant';
  import Icon from '@iconify/svelte';
  import ColoredIcon from '../ColoredIcon.svelte';
  import IconEditModal from './IconEditModal.svelte';
  import NoIconButton from '../editor/NoIconButton.svelte';
  import { iconLibrary, ensureIconLibrary, loadIconLibrary } from '$lib/icons/iconLibrary';
  import { iconUrlSummary } from '$lib/icons/iconManage';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { isOutsideBackground as isWebPicture, notCopiedText } from '$lib/backgrounds/backgroundManage';
  import { iconSetIncluded } from '$lib/icons/iconSets';
  import { copyIconIntoHops, getIconWebAddresses } from '$lib/utils/api';
  import { errorReason, NO_REASON_SHORT } from '$lib/utils/errors';

  interface Props {
    icon?: string;
    iconUrl?: string;
    iconBgColor?: string;
    /** The tile is drawn as text only (no icon). */
    noIcon?: boolean;
    /**
     * Nothing chosen means no icon (a note, a folder, a tab, a detector…): never "text only" or a
     * default icon, and No icon shows only when it has one.
     */
    emptyIsNoIcon?: boolean;
    /** The icon editor offers an icon background colour (off where the thing stores none). */
    background?: boolean;
    /** The field can't be changed now (the reason is said beside it). */
    disabled?: boolean;
    /** The tile's name: an upload's name when its file name gives none. */
    ownerName?: string;
    /** The icon picker is open (the dialog's Escape closes it first). */
    open?: boolean;
    /** The icon is the page's own (found by the lookup or a scan), saved to the icon library when the tile is made. */
    foundCandidate?: boolean;
    /** The icon editor's title, saying what the icon is for (`Icon for icon category "Pets"`); "Edit icon" when not given. */
    editorTitle?: string;
  }

  let {
    icon = $bindable(),
    iconUrl = $bindable(),
    iconBgColor = $bindable(),
    noIcon = $bindable(),
    emptyIsNoIcon = false,
    background = true,
    disabled = false,
    ownerName = '',
    open = $bindable(false),
    foundCandidate = false,
    editorTitle
  }: Props = $props();

  // An image's summary names it from the icon library ("Uploaded icon: <name>").
  $effect(() => {
    if (iconUrl) void ensureIconLibrary();
  });

  const textOnlyChosen = $derived(!emptyIsNoIcon && noIcon === true);
  const nothingChosen = $derived(textOnlyChosen || (emptyIsNoIcon && !icon && !iconUrl));
  // The icon dialog's draft (tenet 5: its Cancel throws away just its changes): copied when it opens, handed
  // to the field only on its Save.
  let draft = $state<{ icon?: string; iconUrl?: string; iconBgColor?: string; noIcon?: boolean }>({});
  let wasOpen = false;
  // Before the dialog draws (effect.pre), so it opens with the field's values, whoever opened it.
  $effect.pre(() => {
    if (open && !wasOpen) draft = { icon, iconUrl, iconBgColor, noIcon };
    wasOpen = open;
  });
  /**
   * The picture this field holds was deleted (in the icon picker): it never keeps pointing at it, whether the
   * icon dialog is then saved or cancelled. It is shown as missing, with what to do, until another icon (or No
   * icon) is chosen — never quietly swapped for the default.
   */
  let deletedPicture = $state('');
  function pictureDeleted(p: { name: string; imageUrl?: string }) {
    if (!p.imageUrl || p.imageUrl !== iconUrl) return;
    iconUrl = undefined;
    icon = '';
    deletedPicture = p.name;
  }
  $effect(() => {
    if (icon || iconUrl || noIcon) deletedPicture = '';
  });

  function saveDraft() {
    icon = draft.icon;
    iconUrl = draft.iconUrl;
    iconBgColor = draft.iconBgColor;
    noIcon = draft.noIcon;
    open = false;
  }

  // ── Not copied into HOPS yet (Task 156): HOPS copies every icon that arrives as a web address into
  // Your icons by itself (on import, and once when it was updated). One it couldn't copy is still a
  // web address: the field says so, with why, and Retry copies it now and uses the copy.
  const webIcon = $derived(!foundCandidate && !!iconUrl && isWebPicture(iconUrl));
  let webWhy = $state<string | null>(null);
  let webWhyFor = '';
  let copyingIcon = $state(false);
  let copyProblem = $state('');
  $effect(() => {
    const u = webIcon ? iconUrl!.trim() : '';
    if (!u || u === webWhyFor) return;
    webWhyFor = u;
    webWhy = null;
    getIconWebAddresses()
      .then((r) => {
        if (webWhyFor === u) webWhy = r.addresses.find((a) => a.url === u)?.reason ?? null;
      })
      .catch((e) => {
        // Why isn't known: said so (never as if there were no reason); the mark and Retry stay.
        if (webWhyFor === u) webWhy = `HOPS couldn't be asked why (${errorReason(e).replace(/[.\s]*$/, '')})`;
      });
  });

  async function tryAgainIcon() {
    const u = (iconUrl ?? '').trim();
    copyingIcon = true;
    copyProblem = '';
    try {
      const r = await copyIconIntoHops(u);
      if (r.copied[u]) {
        iconUrl = r.copied[u];
        void loadIconLibrary();
      } else {
        webWhy = r.failed[u] ?? webWhy;
        copyProblem = `Couldn't copy "${maskUrlSecrets(u)}" into HOPS: ${(r.failed[u] ?? NO_REASON_SHORT).replace(/[.\s]*$/, '.')} Check that the address opens in your browser, then click Retry.`;
      }
    } catch (e) {
      copyProblem = `Couldn't copy into HOPS: ${errorReason(e).replace(/[.\s]*$/, '.')} Click Retry.`;
    } finally {
      copyingIcon = false;
    }
  }

  function chooseNoIcon() {
    icon = '';
    iconUrl = undefined;
    if (!emptyIsNoIcon) noIcon = true;
  }
</script>

<div class="icon-row">
  <button type="button" class="icon-summary" onclick={() => (open = true)} {disabled}>
    <span class="icon-preview-tile"
          class:has-bg={iconBgColor && !nothingChosen}
          class:no-icon={nothingChosen}
          style:background-color={nothingChosen ? undefined : iconBgColor}>
      {#if deletedPicture}
        <!-- The picture it held was deleted: the "unavailable" mark (as a background that can't be shown). -->
        <span class="missing" role="img" aria-label="Icon deleted"><Icon icon="mdi:image-off-outline" width="28" /></span>
      {:else if nothingChosen}
        <!-- nothing: no icon (a tile drawn as text only) -->
      {:else if iconUrl}
        <img use:chosenIconOnError={iconUrl} src={iconSrc(iconUrl, iconBackdrop({ iconBgColor }, $themeBackdrop))} alt="" data-testid="icon-summary-image" />
      {:else if icon}
        <ColoredIcon {icon} width="32" />
      {:else}
        <ColoredIcon icon="mdi:application-outline" width="32" />
      {/if}
    </span>
    <span class="icon-summary-text" data-testid="icon-summary-text">
      {#if deletedPicture}
        Icon deleted
      {:else if textOnlyChosen}
        No icon (name and description only)
      {:else if iconUrl && foundCandidate}
        The page's own icon
      {:else if iconUrl}
        {iconUrlSummary(iconUrl, $iconLibrary)}
      {:else if icon}
        <code>{icon}</code>
      {:else if emptyIsNoIcon}
        No icon
      {:else}
        Default icon
      {/if}
    </span>
    <span class="edit-cta">
      <Icon icon="mdi:pencil" width="16" />
      {nothingChosen ? 'Choose an icon' : 'Edit icon'}
    </span>
  </button>
  {#if !textOnlyChosen && (!emptyIsNoIcon || icon || iconUrl) && !disabled}
    <NoIconButton onclick={chooseNoIcon} />
  {/if}
</div>

{#if deletedPicture}
  <p class="alert-warning field-note" role="status" data-testid="icon-deleted-note">That icon ("{deletedPicture}") was deleted. Choose another, or No icon.</p>
{/if}

{#if webIcon && !deletedPicture && !textOnlyChosen}
  <div class="field-note web-icon-note" data-not-copied>
    <small>{notCopiedText(webWhy)} It shows HOPS's generic icon until a copy works. Click Retry to copy it into HOPS now.</small>
    {#if !disabled}<ActionButton action="retry" small busy={copyingIcon} onclick={() => void tryAgainIcon()} />{/if}
  </div>
  {#if copyProblem}<p class="field-error" role="alert">{copyProblem}</p>{/if}
{/if}

{#if icon && !iconUrl && !deletedPicture && !textOnlyChosen && !iconSetIncluded(icon)}
  <!-- Never fetched (Task 166): it shows HOPS's generic icon until another is chosen. -->
  <p class="alert-warning field-note" role="status" data-testid="icon-set-not-included">"{icon}" is from an icon set HOPS doesn't include, so it shows HOPS's generic icon. Click Edit icon and pick another.</p>
{/if}

{#if foundCandidate && iconUrl && !(noIcon && !emptyIsNoIcon)}
  <small class="found-note" data-testid="found-icon-note">Added to Settings › Icons › Discovered when the tile is made, and the tile uses it from there.</small>
{/if}

{#if open}
  <IconEditModal
    title={editorTitle}
    {ownerName}
    icon={draft.icon}
    iconUrl={draft.iconUrl}
    iconBgColor={draft.iconBgColor}
    {background}
    onIconChange={(v) => { draft.icon = v ?? ''; if (v) draft.noIcon = undefined; }}
    onIconUrlChange={(v) => { draft.iconUrl = v; if (v) draft.noIcon = undefined; }}
    onIconBgColorChange={(v) => (draft.iconBgColor = v)}
    onSave={saveDraft}
    onPictureDeleted={pictureDeleted}
    onClose={() => (open = false)}
  />
{/if}

<style>
  .missing {
    display: inline-flex;
    color: var(--color-warning-text);
  }
  /* app.css .alert-warning draws it; this only spaces it (CA3-12: one look for one kind of note). */
  .field-note {
    margin: 0.35rem 0 0;
  }
  .found-note {
    display: block;
    margin-top: 0.35rem;
    color: var(--text-secondary);
    font-size: var(--font-tiny);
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

  .icon-summary:disabled {
    cursor: not-allowed;
    opacity: var(--disabled-opacity);
  }

  .icon-summary:hover:not(:disabled) {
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
    font-size: var(--font-small);
  }

  .icon-summary-text code {
    font-family: var(--font-mono);
    color: var(--text-primary);
  }

  .edit-cta {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    color: var(--accent-text);
    font-size: var(--font-small);
    font-weight: 500;
  }
  .web-icon-note {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-top: 0.25rem;
  }
</style>
