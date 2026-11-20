<script lang="ts">
  /**
   * THE one slider look (UI rulebook 25, owner ruling 2026-11-20 on consistency audit 3 CA3-10): a label
   * row with the name and the value on the left and a small Reset to default on the right, close above
   * the track; the track (the caller's range input, with its end words or stops) under it; then the
   * hint, linked to the input. OpacitySlider and SizeSlider both draw themselves in it, so every slider
   * in HOPS has the same label, value, Reset and hint.
   *
   * The name alone has the id `<id>-name`, for an input that is named by it without its value.
   * `labelHidden`: the name is said elsewhere (a SettingRow's name): the row shows the value and Reset,
   * and the name stays for screen readers.
   */
  import type { Snippet } from 'svelte';
  import ActionButton from './ActionButton.svelte';

  interface Props {
    /** The range input's id (the label points at it). */
    id: string;
    label: string;
    labelHidden?: boolean;
    /** The value in words ("70%", "Medium", "10"). */
    valueText: string;
    onreset: () => void;
    /** Reset is off (the slider is waiting on another choice). */
    disabled?: boolean;
    hint?: string;
    /** The hint's id (the input's aria-describedby points at it). */
    hintId?: string;
    children: Snippet;
  }

  let { id, label, labelHidden = false, valueText, onreset, disabled = false, hint, hintId, children }: Props = $props();
</script>

<div class="range-field" data-range-field>
  <div class="range-head">
    <label for={id}>
      <span id="{id}-name" class:sr-only={labelHidden}>{label}</span><span class:sr-only={labelHidden}>{': '}</span><span class="range-value">{valueText}</span>
    </label>
    <ActionButton action="reset" small {disabled} onclick={onreset} ariaLabel="Reset to default: {label.toLowerCase()}" />
  </div>
  {@render children()}
  {#if hint}<p class="hint range-hint" id={hintId}>{hint}</p>{/if}
</div>

<style>
  /* One compact slider (Task 94e): the label row close above the track, the hint a small gap below. The
     track's own look is the shared .range-control (app.css). */
  .range-field {
    margin-bottom: 0.5rem;
  }
  .range-head {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
    margin-bottom: 0.125rem;
  }
  .range-hint {
    margin: 0.125rem 0 0;
  }
</style>
