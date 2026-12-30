<script lang="ts">
  import { untrack } from 'svelte';

  interface Props {
    selectedColor?: string;
    onSelect: (color: string | undefined) => void;
    /** Heading shown above the swatch grid. Defaults to "Colour". */
    label?: string;
    /**
     * The label is not shown (a heading above already says it) but stays the swatch group's
     * accessible name.
     */
    hideLabel?: boolean;
    /** Offer the "none" swatch. False where a colour is required (a Colour background). */
    allowNone?: boolean;
    /**
     * The colour stored before the dialog opened. When it isn't one of the swatches it gets a swatch
     * of its own that stays in the grid, so picking another colour never loses it: it can always be
     * picked again. Defaults to the colour selected when the picker opens; null for none.
     */
    savedColor?: string | null;
  }

  let {
    selectedColor,
    onSelect,
    label = 'Colour',
    hideLabel = false,
    allowNone = true,
    savedColor = undefined,
  }: Props = $props();
  const labelId = $props.id();

  // Preset palette. Order roughly follows the colour wheel, then ends with
  // greys + white so a user looking for a neutral lands at the right edge.
  const colorPalette = [
    { name: 'Red', value: '#ef4444' },
    { name: 'Orange', value: '#f97316' },
    { name: 'Amber', value: '#f59e0b' },
    { name: 'Yellow', value: '#eab308' },
    { name: 'Lime', value: '#84cc16' },
    { name: 'Green', value: '#22c55e' },
    { name: 'Emerald', value: '#10b981' },
    { name: 'Teal', value: '#14b8a6' },
    { name: 'Cyan', value: '#06b6d4' },
    { name: 'Sky', value: '#0ea5e9' },
    { name: 'Blue', value: '#3b82f6' },
    { name: 'Indigo', value: '#6366f1' },
    { name: 'Violet', value: '#8b5cf6' },
    { name: 'Purple', value: '#a855f7' },
    { name: 'Fuchsia', value: '#d946ef' },
    { name: 'Pink', value: '#ec4899' },
    { name: 'Rose', value: '#f43f5e' },
    { name: 'Slate', value: '#64748b' },
    { name: 'Black', value: '#000000' },
    { name: 'White', value: '#ffffff' },
  ];

  const same = (a: string | undefined | null, b: string | undefined | null) =>
    !!a && !!b && a.toLowerCase() === b.toLowerCase();
  const inPalette = (c: string) => colorPalette.some((p) => same(p.value, c));

  // A colour is "custom" when it's set but isn't one of the preset swatches.
  let isCustom = $derived(!!selectedColor && !inPalette(selectedColor));

  // The stored colour when it isn't a swatch (read once, on open). It keeps its own swatch, shown
  // as itself, so it is never silently replaced and can be picked again after trying another.
  const kept: string | null = untrack(() => {
    const c = savedColor === undefined ? selectedColor : savedColor;
    return c && !inPalette(c) ? c : null;
  });
  // A colour the browser can't draw (an old free-text value) still gets its swatch, marked "?".
  const keptDrawable = kept !== null && (typeof CSS === 'undefined' || typeof CSS.supports !== 'function' || CSS.supports('color', kept));
  // Named in words, never by its code (owner ruling, Task 74 fix round 1).
  const keptLabel = kept ? (keptDrawable ? 'Your colour' : "Your colour (it can't be shown)") : '';
  let keptSelected = $derived(same(selectedColor, kept));

  // The hex text input. Mirrors the current selection when it's custom; we
  // don't pre-fill it for preset swatches so the user knows it's empty until
  // they intentionally type something.
  let hexDraft = $state('');
  // Why what was typed can't be used, said once the box is left ('' when it can).
  let hexProblem = $state('');
  const NOT_A_CODE =
    "That isn't a colour code, so the colour hasn't changed. Type # and then 6 characters, each 0 to 9 or a to f, or pick a colour above.";

  /** What the box shows for a chosen colour: its code, or nothing for a swatch (the box isn't what chose it). */
  const boxText = (c: string | undefined) => (c && !inPalette(c) ? c : '');
  function showInBox(c: string | undefined) {
    hexDraft = boxText(c);
    hexProblem = '';
  }

  // The box follows the chosen colour when it changes (on opening too, which fills it for a colour of your own),
  // except for the colour being typed in it: what is typed is never rewritten.
  $effect(() => {
    const c = selectedColor;
    untrack(() => {
      if (!same(normaliseHex(hexDraft), c)) showInBox(c);
    });
  });

  // Accept #rgb / #rrggbb (with or without the leading hash). Returns the
  // expanded, lowercase 6-digit form, or null if invalid.
  function normaliseHex(input: string): string | null {
    let v = input.trim().toLowerCase();
    if (v.startsWith('#')) v = v.slice(1);
    if (/^[0-9a-f]{3}$/.test(v)) {
      v = v.split('').map((ch) => ch + ch).join('');
    }
    if (/^[0-9a-f]{6}$/.test(v)) return '#' + v;
    return null;
  }

  /** A swatch, None or the browser's own picker: the box and its words follow at once. */
  function pick(c: string | undefined) {
    showInBox(c);
    onSelect(c);
  }

  function handleHexInput(e: Event) {
    hexDraft = (e.target as HTMLInputElement).value;
    hexProblem = '';
    // Only a whole code chooses while typing: 3 characters may be the start of 6 (takeTyped takes them).
    const code = normaliseHex(hexDraft);
    if (code && hexDraft.trim().replace('#', '').length === 6) onSelect(code);
  }

  /** The box is left, or Enter pressed: takes what is typed, or says why it can't. False when it can't. */
  function takeTyped(): boolean {
    if (hexDraft.trim() === '' || hexDraft === boxText(selectedColor)) {
      showInBox(selectedColor);
      return true;
    }
    const code = normaliseHex(hexDraft);
    if (!code) {
      hexProblem = NOT_A_CODE;
      return false;
    }
    if (same(code, selectedColor)) showInBox(code);
    else pick(code);
    return true;
  }

  let hexBox = $state<HTMLInputElement>();
  /**
   * A dialog's Save asks this first: why what is typed in the box can't be used ('' when there is nothing to stop for),
   * with the box in view and ready to type in. Never saved as if it had been taken.
   */
  export function refusal(): string {
    if (takeTyped()) return '';
    hexBox?.focus();
    return hexProblem;
  }

  function handleHexKey(e: KeyboardEvent) {
    // Enter saves the dialog: never as if something that is no colour code had been taken.
    if (e.key === 'Enter' && !takeTyped()) e.preventDefault();
  }
</script>

<div class="color-picker" role="group" aria-labelledby={labelId}>
  <div id={labelId} class="color-label" class:sr-only={hideLabel}>{label}</div>
  <div class="color-grid">
    {#if allowNone}
    <button
      type="button"
      class="color-swatch none"
      class:selected={!selectedColor}
      onclick={() => pick(undefined)}
      aria-label="None (use theme default)"
      aria-pressed={!selectedColor}
      title="None (use theme default)"
    >
      <span class="none-icon">—</span>
    </button>
    {/if}
    {#each colorPalette as color}
      <button
        type="button"
        class="color-swatch"
        class:selected={selectedColor?.toLowerCase() === color.value.toLowerCase()}
        class:bordered={color.value === '#ffffff' || color.value === '#000000'}
        style:background-color={color.value}
        onclick={() => pick(color.value)}
        aria-label={color.name}
        aria-pressed={selectedColor?.toLowerCase() === color.value.toLowerCase()}
        title={color.name}
      >
      </button>
    {/each}
    {#if kept}
      <button
        type="button"
        class="color-swatch kept bordered"
        class:unknown={!keptDrawable}
        class:selected={keptSelected}
        style:background-color={keptDrawable ? kept : undefined}
        onclick={() => pick(kept)}
        aria-label={keptLabel}
        aria-pressed={keptSelected}
        title={keptLabel}
        data-kept-colour
      >
        {#if !keptDrawable}<span class="none-icon" aria-hidden="true">?</span>{/if}
      </button>
    {/if}
  </div>

  <div class="custom-row">
    <label class="custom-picker-label" title="Pick any colour">
      <input
        type="color"
        class="custom-picker-input"
        value={isCustom ? selectedColor : '#888888'}
        onchange={(e) => pick(e.currentTarget.value)}
      />
      <span
        class="custom-picker-swatch"
        class:selected={isCustom && !keptSelected}
        style:background-color={isCustom && !keptSelected ? selectedColor : undefined}
        aria-hidden="true"
      >
        <!-- Diagonal rainbow band hints "any colour you like"; a picked custom colour shows as itself -->
        {#if !(isCustom && !keptSelected)}<span class="rainbow"></span>{/if}
      </span>
      <span class="custom-picker-text">Custom</span>
    </label>
    <input
      type="text"
      bind:this={hexBox}
      class="hex-input"
      aria-label="Custom colour (hex)"
      placeholder="#rrggbb"
      maxlength="7"
      value={hexDraft}
      oninput={handleHexInput}
      onblur={takeTyped}
      onkeydown={handleHexKey}
      aria-invalid={hexProblem ? 'true' : undefined}
      aria-describedby={hexProblem ? `${labelId}-problem` : undefined}
      spellcheck="false"
      autocomplete="off"
    />
  </div>
  {#if hexProblem}<p class="field-error" id={`${labelId}-problem`} role="alert">{hexProblem}</p>{/if}
</div>

<style>
  .color-picker {
    margin-bottom: 1rem;
  }

  .color-label {
    font-weight: 500;
    font-size: var(--font-small);
    color: var(--text-primary);
    margin-bottom: 0.5rem;
  }

  .color-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(2.5rem, 1fr));
    gap: 0.5rem;
  }

  .color-swatch {
    width: 2.5rem;
    height: 2.5rem;
    border-radius: 0.375rem;
    border: 2px solid transparent;
    cursor: pointer;
    transition: all 0.2s;
    position: relative;
  }

  /* White needs a visible outline against the modal's dark background or
     it disappears entirely. */
  .color-swatch.bordered {
    border: 2px solid var(--border);
  }

  .color-swatch.unknown {
    background: var(--bg-tertiary);
    display: flex;
    align-items: center;
    justify-content: center;
  }

  .color-swatch.none {
    background: var(--bg-tertiary);
    border: 2px dashed var(--border);
    display: flex;
    align-items: center;
    justify-content: center;
  }

  .none-icon {
    color: var(--text-secondary);
    font-size: 1.25rem;
    font-weight: bold;
  }

  .color-swatch:hover {
    transform: scale(1.1);
    border-color: var(--text-secondary);
  }

  .color-swatch.selected {
    border-color: var(--accent-solid);
    box-shadow: 0 0 0 2px var(--bg-primary), 0 0 0 4px var(--accent-solid);
  }

  .color-swatch.none.selected,
  .color-swatch.bordered.selected {
    border-style: solid;
    border-color: var(--accent-solid);
    box-shadow: 0 0 0 2px var(--bg-primary), 0 0 0 4px var(--accent-solid);
  }

  /* Custom colour row */
  .custom-row {
    display: flex;
    align-items: center;
    gap: 0.75rem;
    margin-top: 0.75rem;
  }

  .custom-picker-label {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    cursor: pointer;
    user-select: none;
  }

  /* The real <input type="color"> sits invisible on top of our styled
     swatch — clicking the swatch opens the native picker. */
  .custom-picker-input {
    position: absolute;
    opacity: 0;
    width: 2.5rem;
    height: 2.5rem;
    cursor: pointer;
    margin: 0;
  }

  .custom-picker-swatch {
    position: relative;
    display: inline-block;
    width: 2.5rem;
    height: 2.5rem;
    border-radius: 0.375rem;
    border: 2px solid var(--border);
    overflow: hidden;
    transition: all 0.2s;
  }

  /* The input is see-through, so its focus is drawn on the swatch it sits over. */
  .custom-picker-input:focus-visible + .custom-picker-swatch {
    outline: 2px solid var(--accent-solid);
    outline-offset: 2px;
  }

  .custom-picker-swatch .rainbow {
    position: absolute;
    inset: 0;
    background: conic-gradient(
      from 0deg,
      #ef4444, #f59e0b, #eab308, #22c55e, #06b6d4,
      #3b82f6, #8b5cf6, #ec4899, #ef4444
    );
  }

  .custom-picker-label:hover .custom-picker-swatch {
    transform: scale(1.1);
    border-color: var(--text-secondary);
  }

  .custom-picker-swatch.selected {
    border-color: var(--accent-solid);
    box-shadow: 0 0 0 2px var(--bg-primary), 0 0 0 4px var(--accent-solid);
  }

  .custom-picker-text {
    font-size: var(--font-small);
  }

  .hex-input {
    flex: 1;
    max-width: 9rem;
    font-family: var(--font-mono);
  }

  /* Readable placeholder (>= 4.5:1); the browser default grey is 3.2–4.2:1. */
  .hex-input::placeholder {
    color: var(--text-secondary);
    opacity: 1;
  }
</style>
