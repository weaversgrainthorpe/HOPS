<script lang="ts">
  /**
   * The Text colour choice (Auto / Light / Dark), the same control on the tile and the folder dialog.
   * Auto is the one rule (white or black by APCA, the colour drawn so it reaches 4.5:1). `contrast` is
   * the contrast of an explicit choice that is not Auto's pick and is hard to read on the colour, or
   * null: the warning is shown only then (never for Auto's pick, and never where there is no fill to
   * measure against). `noColourNote` is said when the
   * choice has no effect yet (an item with no colour of its own shows the theme's text), so picking
   * Light or Dark is never silently ignored. The component has no outer margin: each dialog spaces it.
   */
  import { MIN_TEXT_CONTRAST, type TextColorMode } from '$lib/utils/colorContrast';
  import ActionButton from '../shared/ActionButton.svelte';

  interface Props {
    value: TextColorMode;
    /** The radio group's name (unique per dialog). */
    name: string;
    contrast?: number | null;
    /** Shown under the choice when it has no effect yet, e.g. "Text colour applies when the tile has a colour." */
    noColourNote?: string | null;
  }
  let { value = $bindable(), name, contrast = null, noColourNote = null }: Props = $props();
  const CHOICES: [TextColorMode, string][] = [['auto', 'Auto'], ['light', 'Light'], ['dark', 'Dark']];
</script>

<fieldset class="text-colour" data-text-colour aria-labelledby="{name}-legend">
  <!-- Decision 5 (phase 3.2b step 14): Auto is the default, stored absent; the same Reset as the sliders (RangeField). -->
  <div class="choice-head">
    <span class="legend"><span id="{name}-legend">Text colour</span>: <span class="choice-value" data-text-colour-value>{value === 'auto' ? 'Default' : value === 'light' ? 'Light' : 'Dark'}</span></span>
    <ActionButton action="reset" small disabled={value === 'auto'} onclick={() => (value = 'auto')} ariaLabel="Reset to default: text colour" />
  </div>
  <div class="choice-row">
    {#each CHOICES as [v, label] (v)}
      <label class="choice">
        <input type="radio" {name} value={v} bind:group={value} />
        {label}
      </label>
    {/each}
  </div>
  {#if noColourNote}
    <p class="hint" data-no-colour-note>{noColourNote}</p>
  {/if}
  {#if contrast !== null && Number.isFinite(contrast) && value !== 'auto'}
    <p class="problem" role="status" data-contrast-warning>
      {value === 'light' ? 'Light' : 'Dark'} text is hard to read on this colour (contrast {contrast.toFixed(1)}:1,
      needs {MIN_TEXT_CONTRAST}:1). Choose Auto or another colour.
    </p>
  {/if}
</fieldset>

<style>
  .text-colour {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    margin: 0;
    border: none;
    padding: 0;
    min-width: 0;
  }
  .legend {
    padding: 0;
  }
  .choice-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
    margin-bottom: 0.5rem;
  }
  .choice-row {
    display: flex;
    flex-wrap: wrap;
    gap: 1rem;
  }
  .choice {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    font-weight: 400;
    color: var(--text-primary);
  }
  .hint {
    margin: 0;
  }
  /* On every preset, light and dark, the error text token reaches 4.5:1. */
  .problem {
    margin: 0;
    color: var(--color-error-text);
    font-size: var(--font-small);
  }
</style>
