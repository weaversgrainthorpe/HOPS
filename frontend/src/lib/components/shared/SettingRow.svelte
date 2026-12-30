<script lang="ts">
  import type { Snippet } from 'svelte';

  /**
   * THE layout of one setting (UI rulebook "One setting's layout", Task 94), on Settings › Global settings and on
   * Edit dashboard › Settings. On the left: the name (bold), its explanation under it, then any note or warning
   * (`.setting-note`), then any small print (`meta`). On the right: the control in a column of its own width, then
   * the row's buttons (Reset to default / Discard / Save) in a column of theirs, so controls and buttons line up
   * down the page. The control and the buttons line up with the name's first line. Narrow (under 54rem): the text
   * on top; the control and its buttons on one line under it, wrapping if they do not fit.
   *
   * A list of rows goes in an app.css `.setting-rows`: one panel, a thin line between rows (Task 94c). The column
   * widths can be set by the list with `--setting-control-width` and `--setting-actions-width` (default 15rem and
   * 20.5rem, Global settings' own: the select's longest choice, and its three buttons).
   */
  interface Props {
    /** The setting's name: a <label for> its control, or an element whose id the control names. */
    name: Snippet;
    /** The tags beside the name (Default (…), Applies after restart…), after the reason the row can't be changed. */
    tags?: Snippet;
    /** The explanation under the name. */
    desc?: Snippet;
    descId?: string;
    /** Notes and warnings under the explanation (each a `.setting-note`, or a plain line). */
    notes?: Snippet;
    /** Small print under them (Can be set from … to …). */
    meta?: Snippet;
    control: Snippet;
    /** The row's buttons (none: no buttons column; the control's column still has its width). */
    actions?: Snippet;
    /** Changed and not saved yet: the row's edge is the accent colour. */
    dirty?: boolean;
    /**
     * The setting can't be changed for now, and why, in a few words from the reader's side ("only used while sending
     * is On"): said straight after the name, "Port — only used while sending is On" (owner, 2026-12-12). The row's
     * words and tags keep their full colour; only the control is disabled (the caller sets `disabled` on it, never
     * only read-only) and drawn in the one disabled-control look. The row's note says what to do.
     */
    unavailable?: string;
    /** data-setting on the row. */
    setting?: string;
    /** The row is a group named by this element id (a set of radios). */
    groupLabelledby?: string;
    testid?: string;
  }

  let { name, tags, desc, descId, notes, meta, control, actions, dirty = false, unavailable = '', setting, groupLabelledby, testid }: Props = $props();
</script>

<div class="setting-row" data-setting-row role={groupLabelledby ? 'group' : undefined} aria-labelledby={groupLabelledby} data-testid={testid}>
  <div class="row" class:dirty class:unavailable={!!unavailable} data-setting={setting}>
    <div class="row-label">
      <div class="label-text">
        {#if unavailable}
          <!-- The name and why it can't be changed read as one line of text, wrapping word by word. -->
          <span class="name-why">{@render name()} <span class="unavailable-why">— {unavailable}</span></span>
        {:else}
          {@render name()}
        {/if}
        {@render tags?.()}
      </div>
      {#if desc}<div class="desc" id={descId}>{@render desc()}</div>{/if}
      {@render notes?.()}
      {#if meta}<div class="meta">{@render meta()}</div>{/if}
    </div>
    <div class="row-input" class:no-actions={!actions}>
      <div class="row-control">{@render control()}</div>
      {#if actions}<div class="row-actions">{@render actions()}</div>{/if}
    </div>
  </div>
</div>

<style>
  /* Each row is its own container, so the row (not the screen) decides when it stacks. */
  .setting-row {
    container-type: inline-size;
  }

  /* One row of the list's panel (app.css .setting-rows draws the panel and the lines between rows). The text and
     the control share the first line: the control (and its buttons) line up with the name's first line. */
  .row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 1rem;
    padding: 0.5rem 1rem;
    align-items: first baseline;
  }

  /* Changed and not saved: an accent edge down the row's left side. */
  .row.dirty {
    box-shadow: inset 3px 0 0 var(--accent-solid);
  }

  /* Can't be changed for now (owner, 2026-12-12): the name, its reason, its tags, the explanation and the notes keep
     their full colour. Only the control is disabled, in the one look of a disabled field (as the sign-in and password
     fields have it): dimmed by --disabled-opacity, with the not-allowed pointer. A disabled button has that look from
     app.css already. */
  .row.unavailable .row-control :global(:is(input, select, textarea):disabled) {
    opacity: var(--disabled-opacity);
    cursor: not-allowed;
  }
  /* Why it can't be changed, beside the name: plain words, not bold, in the explanation's colour. */
  .unavailable-why {
    font-weight: 400;
    color: var(--text-secondary);
  }

  .label-text {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem;
  }
  .label-text :global(.badge) {
    white-space: normal;
  }

  .desc {
    color: var(--text-secondary);
    font-size: var(--font-small);
    margin: 0.125rem 0 0.375rem;
  }
  /* Nothing under it: no extra space before the control (stacked) or the row's end. */
  .desc:last-child {
    margin-bottom: 0;
  }

  /* A note or warning about this setting (reduced motion, waiting for a restart, status checks Off above),
     said where the setting is: under its explanation, edged in the warning colour. */
  .row-label :global(.setting-note) {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    margin: 0 0 0.375rem;
    padding: 0.35rem 0.6rem;
    border-left: 3px solid var(--color-warning);
    border-radius: 0.25rem;
    background: var(--bg-tertiary);
    color: var(--text-primary);
    font-size: var(--font-small);
  }
  /* The icon keeps its size however long the note is. */
  .row-label :global(.setting-note > svg) {
    flex-shrink: 0;
  }

  .meta {
    color: var(--text-secondary);
    font-size: var(--font-tiny);
    display: flex;
    align-items: center;
    gap: 0.75rem;
    flex-wrap: wrap;
  }
  /* No small print to say (the setting has no range): no empty line. */
  .meta:empty {
    display: none;
  }
  .desc:has(+ .meta:empty) {
    margin-bottom: 0;
  }
  .meta :global(code) {
    background: var(--bg-tertiary);
    padding: 0 0.3em;
    border-radius: 3px;
  }

  .row-input {
    display: grid;
    grid-template-columns: var(--setting-control-width, 15rem) var(--setting-actions-width, 20.5rem);
    column-gap: 0.75rem;
    align-items: first baseline;
  }
  /* No buttons: no buttons column, so the name and explanation get its room. */
  .row-input.no-actions {
    grid-template-columns: var(--setting-control-width, 15rem);
  }

  .row-control {
    display: flex;
    flex-direction: column;
    gap: 0.5rem;
    align-items: flex-start;
    min-width: 0;
  }

  .row-input :global(input),
  .row-input :global(textarea),
  .row-input :global(select) {
    box-sizing: border-box;
    max-width: 100%;
  }
  /* A select is as wide as its longest option; a number box is sized inline from its largest value. */
  .row-input :global(select) {
    width: auto;
  }
  .row-input :global(textarea) {
    resize: vertical;
  }

  /* A tick box with On or Off (or what it does) beside it: app.css .bool-toggle, the one look (also under the Time
     zone map). */
  /* 0 means off: the tick box, then the amount beside it. */
  .row-input :global(.zero-off) {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.5rem 1rem;
  }

  /* The row's buttons: right-aligned in their column, so they never move. */
  .row-actions {
    white-space: nowrap;
    display: flex;
    justify-content: flex-end;
    gap: 0.5rem;
    flex-wrap: wrap;
  }

  /* Narrow (a phone, a tablet beside the settings sidebar, a dialog on a small screen): the text on top; the
     control and its buttons on one line under it, wrapping if they do not fit. */
  @container (max-width: 54rem) {
    .row {
      grid-template-columns: minmax(0, 1fr);
      /* Stacked: the control follows its text closely, not a column's width away. */
      gap: 0.5rem;
    }
    .row-input {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 0.5rem 1rem;
    }
    .row-control {
      max-width: 100%;
    }
    /* The buttons on a line of their own under the control, at the row's left edge: the same place on every row. */
    .row-actions {
      justify-content: flex-start;
      flex-basis: 100%;
    }
  }
</style>
