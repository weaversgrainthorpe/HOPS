<script lang="ts">
  /**
   * THE Colour section of the tile, folder and tab dialogs: colour, background opacity, text colour,
   * text opacity and icon opacity, the same controls in the same order everywhere. A level leaves out
   * only what it truly lacks: `iconOpacity` is shown only where the item shows an icon, and a
   * see-through look (an outlined folder) has no background opacity (`noBackgroundOpacity` says why).
   * `children` goes under the colour picker (e.g. a colour that can't be read).
   */
  import type { Snippet } from 'svelte';
  import ColorPicker from '../admin/ColorPicker.svelte';
  import OpacitySlider from '../admin/OpacitySlider.svelte';
  import TextColourSetting from './TextColourSetting.svelte';
  import type { TextColorMode } from '#lib/utils/colorContrast.ts';

  interface Props {
    /** 'entry', 'folder' or 'tab': the ids of its controls (entry-bg-opacity, folder-text-color…). */
    idPrefix: string;
    color: string | undefined;
    onColor: (c: string | undefined) => void;
    opacity: number | undefined;
    onOpacity: (o: number | undefined) => void;
    textColor: TextColorMode;
    textOpacity: number | undefined;
    onTextOpacity: (o: number | undefined) => void;
    iconOpacity: number | undefined;
    onIconOpacity: (o: number | undefined) => void;
    /** The item shows an icon (a chosen one, or a default): offer Icon opacity. */
    showIconOpacity: boolean;
    /** Why there is no background opacity (a see-through look), or null to show it. */
    noBackgroundOpacity?: string | null;
    contrast?: number | null;
    noColourNote?: string | null;
    children?: Snippet;
    /**
     * The section's heading (default "Colour"). A note's is "Note colour" (Task 120), so it can't be read as
     * part of the pin settings just above it. The swatch group keeps its own (hidden) name, "Colour": the
     * heading is said once, not twice.
     */
    title?: string;
  }
  let {
    idPrefix, color, onColor, opacity, onOpacity, textColor = $bindable(), textOpacity, onTextOpacity, iconOpacity, onIconOpacity,
    showIconOpacity, noBackgroundOpacity = null, contrast = null, noColourNote = null, children, title = 'Colour'
  }: Props = $props();

  let picker = $state<ColorPicker>();
  /** The picker's refusal (a typed code that is no colour), for the dialog's Save: said under its box. */
  export const refusal = (): string => picker?.refusal() ?? '';
</script>

<section class="dialog-section" aria-labelledby="{idPrefix}-colour-heading" data-colour-block>
  <h3 id="{idPrefix}-colour-heading" class="part-title">{title}</h3>
  <div class="stack">
    <ColorPicker bind:this={picker} label="Colour" hideLabel selectedColor={color} onSelect={onColor} />
    {@render children?.()}
    <!-- The opacity fades the background only; the text and the icon have their own (a tile's status
         badge is never faded). -->
    {#if noBackgroundOpacity}
      <p class="hint" data-outline-note>{noBackgroundOpacity}</p>
    {:else}
      <OpacitySlider id="{idPrefix}-bg-opacity" label="Background opacity" {opacity} onSelect={onOpacity} />
    {/if}
    <TextColourSetting name="{idPrefix}-text-color" bind:value={textColor} {contrast} {noColourNote} />
    <OpacitySlider id="{idPrefix}-text-opacity" label="Text opacity" defaultValue={1} opacity={textOpacity} onSelect={onTextOpacity} />
    {#if showIconOpacity}
      <OpacitySlider id="{idPrefix}-icon-opacity" label="Icon opacity" defaultValue={1} opacity={iconOpacity} onSelect={onIconOpacity} />
    {/if}
  </div>
</section>

<style>
  /* The dialogs' section look (each dialog styles its own sections the same way). */
  .dialog-section {
    margin: 1.5rem 0 0;
    padding-top: 1.25rem;
    border-top: 1px solid var(--border);
  }
  .part-title {
    margin: 0 0 0.85rem;
    font-size: 1rem;
    font-weight: 600;
    color: var(--text-primary);
  }
  .stack {
    display: flex;
    flex-direction: column;
    gap: 1rem;
  }
  .hint {
    margin: 0;
  }
</style>
