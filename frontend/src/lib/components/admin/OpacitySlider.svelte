<script lang="ts">
  import ActionButton from '../shared/ActionButton.svelte';

  /**
   * THE slider for an opacity or another amount on a scale (UI rulebook 25, same-job audit D2): a tile's,
   * folder's or tab's background, text and icon opacity, a background's show-through, its overlay darkness
   * and (with `unit`) its overlay blur. One look, one Reset, the label tied to the input.
   *
   * Opacity (the default): `opacity` is 0–1 and shows as a percentage. With `unit` it is the amount itself
   * (blur: 0–20 px) between `min` and `max`.
   */
  interface Props {
    opacity?: number;
    onSelect: (opacity: number | undefined) => void;
    /** Visible label (default "Opacity"). */
    label?: string;
    /** Input id; must be unique when several sliders share a dialog. */
    id?: string;
    /** The value shown for an unset field and restored by Reset (default 0.95). */
    defaultValue?: number;
    /** Reset writes this value instead of clearing the field (the field has no "unset"). */
    resetValue?: number;
    /** The words at the two ends. Opacity: "See-through" and "Solid". */
    minLabel?: string;
    maxLabel?: string;
    /** A quiet line under the slider saying what it does. */
    hint?: string;
    /** An amount instead of a percentage (blur), between min and max, with its unit word ("" for none:
     *  blur is a plain number between its ends, None and Heavy; "px" is a developer unit, PW3-24). */
    unit?: string;
    min?: number;
    max?: number;
    step?: number;
    /** Waiting on another choice (a transition duration while the transition is Instant). */
    disabled?: boolean;
  }

  let {
    opacity,
    onSelect,
    label = 'Opacity',
    id = 'opacity',
    defaultValue = 0.95,
    resetValue,
    minLabel = 'See-through',
    maxLabel = 'Solid',
    hint,
    unit,
    min = 0,
    max = 20,
    step = 1,
    disabled = false
  }: Props = $props();

  const isAmount = $derived(unit !== undefined);
  const lo = $derived(isAmount ? min : 0);
  const hi = $derived(isAmount ? max : 100);

  // A stored value is shown inside the scale; anything non-numeric shows the default.
  const toShown = (o: number | undefined) => {
    const v = typeof o === 'number' && Number.isFinite(o) ? o : defaultValue;
    return isAmount ? Math.min(max, Math.max(min, v)) : Math.min(1, Math.max(0, v)) * 100;
  };

  // svelte-ignore state_referenced_locally
  let shown = $state(toShown(opacity));

  $effect(() => {
    shown = toShown(opacity);
  });

  function handleInput(e: Event) {
    const value = Number((e.target as HTMLInputElement).value);
    shown = value;
    onSelect(isAmount ? value : value / 100);
  }

  function handleReset() {
    if (resetValue !== undefined) {
      shown = toShown(resetValue);
      onSelect(resetValue);
    } else {
      shown = toShown(defaultValue);
      onSelect(undefined);
    }
  }

  const valueText = $derived(isAmount ? (unit ? `${shown} ${unit}` : `${shown}`) : `${Math.round(shown)}%`);
</script>

<div class="opacity-slider">
  <div class="opacity-header">
    <label for={id}>{label}: {valueText}</label>
    <ActionButton action="reset" small {disabled} onclick={handleReset} ariaLabel="Reset to default: {label.toLowerCase()}" />
  </div>
  <input
    {id}
    type="range"
    min={lo}
    max={hi}
    step={isAmount ? step : 1}
    value={shown}
    {disabled}
    oninput={handleInput}
    aria-valuetext={valueText}
    aria-describedby={hint ? `${id}-hint` : undefined}
    class="range-control"
  />
  <div class="range-ends" aria-hidden="true">
    <span>{minLabel}</span>
    <span>{maxLabel}</span>
  </div>
  {#if hint}<p class="hint range-hint" id="{id}-hint">{hint}</p>{/if}
</div>

<style>
  /* One compact slider (task 94e): label row close above the track, end words just under it, the hint a
     small gap below. The track's own look is the shared .range-control (app.css). */
  .opacity-slider {
    margin-bottom: 0.5rem;
  }

  .opacity-header {
    display: flex;
    justify-content: space-between;
    align-items: center;
    gap: 0.5rem;
    flex-wrap: wrap;
    margin-bottom: 0.125rem;
  }

  .range-control:disabled {
    opacity: var(--disabled-opacity);
    cursor: not-allowed;
  }

  .range-ends {
    display: flex;
    justify-content: space-between;
    font-size: var(--font-tiny);
    color: var(--text-secondary);
    /* The track box is 24px tall around a thin line: tuck the words into its spare space. */
    margin-top: -4px;
    line-height: 1.2;
  }

  .range-hint {
    margin: 0.125rem 0 0;
  }
</style>
