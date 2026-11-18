<script lang="ts">
  import type { Snippet } from 'svelte';

  /**
   * THE number with a unit (UI rulebook 21, same-job audit D16): a box for the amount, then the unit word
   * (app.css .setting-unit) or a unit choice (`unitChoice`, e.g. hours or days). The text is kept as typed:
   * the caller checks it with `amountProblem` (lib/settings/units.ts) and passes the sentence as `error`,
   * which states the range. HOPS never clamps a value silently.
   */
  interface Props {
    id: string;
    /** The amount as typed (bindable). */
    value?: string;
    /** The unit word after the box ("seconds", "MB"). */
    unit?: string;
    /** A unit choice after the box instead of a fixed word (hours or days, minutes or hours). */
    unitChoice?: Snippet;
    /** Whole numbers (the default) or decimals (1.5 days, 2.5 MB). */
    decimal?: boolean;
    /** The accessible name when no visible <label for={id}> names the box. */
    ariaLabel?: string;
    ariaLabelledby?: string;
    /** Other descriptions (a hint) for aria-describedby. */
    describedby?: string;
    /** Why the amount can't be used, stating the range; shown under the box. */
    error?: string | null;
    /** The box's width, for the expected value (default: 6rem). */
    width?: string;
    readonly?: boolean;
    disabled?: boolean;
    oninput?: (text: string) => void;
    onchange?: (text: string) => void;
    onkeydown?: (e: KeyboardEvent) => void;
  }

  let {
    id,
    value = $bindable(''),
    unit,
    unitChoice,
    decimal = false,
    ariaLabel,
    ariaLabelledby,
    describedby,
    error = null,
    width = '6rem',
    readonly = false,
    disabled = false,
    oninput,
    onchange,
    onkeydown
  }: Props = $props();

  const unitId = $derived(unit ? `${id}-unit` : undefined);
  const errorId = $derived(error ? `${id}-error` : undefined);
  const described = $derived([errorId, describedby, unitId].filter(Boolean).join(' ') || undefined);
</script>

<span class="amount-field">
  <input
    {id}
    type="text"
    inputmode={decimal ? 'decimal' : 'numeric'}
    autocomplete="off"
    style:width
    value={value ?? ''}
    {readonly}
    {disabled}
    aria-label={ariaLabel}
    aria-labelledby={ariaLabelledby}
    aria-readonly={readonly ? 'true' : undefined}
    aria-invalid={error ? 'true' : undefined}
    aria-describedby={described}
    oninput={(e) => { value = e.currentTarget.value; oninput?.(value); }}
    onchange={(e) => onchange?.(e.currentTarget.value)}
    {onkeydown}
  />
  {#if unitChoice}
    {@render unitChoice()}
  {:else if unit}
    <span class="setting-unit" id={unitId}>{unit}</span>
  {/if}
</span>
{#if error}
  <p class="field-error" id={errorId} role="alert">{error}</p>
{/if}

<style>
  .amount-field {
    display: inline-flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
    max-width: 100%;
  }
  .amount-field input {
    max-width: 100%;
    min-width: 4rem;
  }
</style>
