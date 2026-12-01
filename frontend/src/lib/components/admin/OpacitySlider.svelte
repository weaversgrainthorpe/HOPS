<script lang="ts">
  import RangeField from '../shared/RangeField.svelte';

  /**
   * THE slider for an opacity or another amount on a scale (UI rulebook 25, same-job audit D2): a tile's,
   * folder's or tab's background, text and icon opacity, a background's show-through, its overlay darkness
   * and (with `unit`) its overlay blur. One look, one Reset, the label tied to the input.
   *
   * Opacity (the default): `opacity` is 0–1 and shows as a percentage. With `amount` it is the amount
   * itself (blur, a transition's seconds) between `min` and `max`, followed by `unit` when there is one.
   * Its look is THE slider look, RangeField (CA3-10), which SizeSlider shares.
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
    /** An amount instead of a percentage (blur, seconds), between min and max. Said explicitly: never
     *  inferred from `unit` (Task 106 fix round 1, M9). */
    amount?: boolean;
    /** The amount's unit word after the value ("s"); none for a plain number (blur: None to Heavy, PW3-24). */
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
    amount = false,
    unit,
    min = 0,
    max = 20,
    step = 1,
    disabled = false
  }: Props = $props();

  const isAmount = $derived(amount);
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

  // Decision 5 (phase 3.2b step 14): a value at its default is stored absent, and an absent one says "Default" (its
  // track still shows where the default sits).
  const isDefault = $derived(resetValue === undefined && !(typeof opacity === 'number' && Number.isFinite(opacity)));
  const valueText = $derived(
    isDefault ? 'Default' : isAmount ? (unit ? `${shown} ${unit}` : `${shown}`) : `${Math.round(shown)}%`
  );
</script>

<RangeField {id} {label} {valueText} onreset={handleReset} {disabled} {hint} hintId={hint ? `${id}-hint` : undefined}>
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
</RangeField>

<style>
  /* The label row, Reset and hint are RangeField's; the track's look is the shared .range-control. */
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
</style>
