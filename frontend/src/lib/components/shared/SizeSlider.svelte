<script lang="ts">
  /**
   * THE size slider (UI rulebook 25): the five sizes as named stops. Its look is THE slider look,
   * RangeField, shared with OpacitySlider (owner ruling on CA3-10): the name and the size in words above
   * the track, Reset to default (Medium, HOPS's default size), and the hint under it.
   */
  import { ITEM_SIZES, SIZE_LABELS, sizeOf } from '$lib/layout/geometry';
  import type { ItemSize } from '$lib/types/layout';
  import RangeField from './RangeField.svelte';

  interface Props {
    value: ItemSize;
    /** The slider's name, shown above it (or only to screen readers with `labelHidden`). */
    label?: string;
    /** The name is shown elsewhere (a SettingRow's name). */
    labelHidden?: boolean;
    id?: string;
    disabled?: boolean;
    invalid?: boolean;
    /** Extra ids the input is described by (a field error); the hint is linked by itself. */
    describedby?: string;
    hint?: string;
    /** What Reset to default sets (HOPS's default size, Medium). */
    defaultValue?: ItemSize;
    onchange?: (v: ItemSize) => void;
  }

  let {
    value, label = 'Size', labelHidden = false, id, disabled = false, invalid = false, describedby, hint, defaultValue = 'medium', onchange
  }: Props = $props();
  const ownId = $props.id();
  const inputId = $derived(id ?? `${ownId}-size`);
  const hintId = $derived(hint ? `${inputId}-hint` : undefined);
  const described = $derived([hintId, describedby].filter(Boolean).join(' ') || undefined);

  const index = $derived(ITEM_SIZES.indexOf(sizeOf(value)));

  function onInput(e: Event) {
    const i = Number((e.currentTarget as HTMLInputElement).value);
    const next = ITEM_SIZES[i];
    if (next && next !== sizeOf(value)) onchange?.(next);
  }

  // Arrow keys step exactly one size (the browser already does for a range; this makes it explicit).
  function onKey(e: KeyboardEvent) {
    const d = e.key === 'ArrowRight' || e.key === 'ArrowUp' ? 1 : e.key === 'ArrowLeft' || e.key === 'ArrowDown' ? -1 : 0;
    if (!d) return;
    e.preventDefault();
    const next = ITEM_SIZES[Math.min(ITEM_SIZES.length - 1, Math.max(0, index + d))];
    if (next !== sizeOf(value)) onchange?.(next);
  }
</script>

<RangeField id={inputId} {label} {labelHidden} valueText={SIZE_LABELS[ITEM_SIZES[index]]} {disabled} {hint} {hintId}
  onreset={() => { if (sizeOf(value) !== defaultValue) onchange?.(defaultValue); }}>
<div class="size-slider">
  <input
    id={inputId}
    aria-labelledby="{inputId}-name"
    class="range-control"
    type="range"
    min="0"
    max={ITEM_SIZES.length - 1}
    step="1"
    value={index}
    {disabled}
    aria-valuetext={SIZE_LABELS[ITEM_SIZES[index]]}
    aria-invalid={invalid ? 'true' : undefined}
    aria-describedby={described}
    oninput={onInput}
    onkeydown={onKey}
    onchange={onInput}
  />
  <div class="stops" aria-hidden="true">
    {#each ITEM_SIZES as s, i (s)}
      <span class="stop stop-{i}" class:named={i % 2 === 0} style="left: {(i / (ITEM_SIZES.length - 1)) * 100}%">
        <span class="tick"></span>
        {#if i % 2 === 0}<span class="stop-label">{SIZE_LABELS[s]}</span>{/if}
      </span>
    {/each}
  </div>
</div>
</RangeField>

<style>
  .size-slider {
    --thumb: 18px;
    padding: 0 calc(var(--thumb) / 2);
    max-width: 22rem;
  }
  /* Disabled (a folder's one size while its items are each at their own size): visibly waiting. */
  input:disabled {
    cursor: not-allowed;
    opacity: var(--disabled-opacity);
  }
  .size-slider:has(input:disabled) .stops {
    opacity: var(--disabled-opacity);
  }
  input:focus-visible {
    outline: 2px solid var(--accent-solid, var(--accent));
    outline-offset: 2px;
  }
  .stops {
    position: relative;
    height: 1.75rem;
    margin-top: 0;
  }
  .stop {
    position: absolute;
    top: 0;
    display: flex;
    flex-direction: column;
    align-items: center;
    transform: translateX(-50%);
    font-size: var(--font-tiny);
    color: var(--text-secondary, inherit);
  }
  .tick {
    width: 2px;
    height: 6px;
    border-radius: 1px;
    background: color-mix(in srgb, var(--accent-solid, currentColor) 55%, transparent);
  }
  .stop-label {
    margin-top: 2px;
    white-space: nowrap;
  }
  /* The end labels start/end at their tick instead of centring on it, so they
     never hang past the control's edge. */
  .stop-0 {
    align-items: flex-start;
    transform: none;
  }
  .stop-4 {
    align-items: flex-end;
    transform: translateX(-100%);
  }
</style>
