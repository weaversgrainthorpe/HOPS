<script lang="ts">
  // The status-check row of the tile, folder, tab and dashboard dialogs. A tile is On or Off; a
  // dashboard, tab or folder is a gate, On or Off, for every tile inside it (stored as
  // enabled / disabled). The row says when an Off gate above stops this one (or the tile) having any effect. The value is
  // the dialog's own state (saved with the dialog; Cancel discards it).
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import SettingRow from '$lib/components/shared/SettingRow.svelte';
  import {
    contextGateName, dashboardBase, gatePlace, gatesAbove, type Block, type GateSetting, type StatusContext, type TileSetting
  } from '$lib/editor/statusChecks';
  import { statusBaseFor, refreshStatusBase, type BaseState } from '$lib/stores/statusCheckBase';
  import { session } from '$lib/stores/editSession';

  interface Props {
    level: 'tile' | 'folder' | 'tab' | 'dashboard';
    /** A tile's On / Off, or a gate's Enabled / Disabled ('invalid': a wrong-typed stored value). */
    value: TileSetting | GateSetting;
    /** The levels above; without it the row can't say whether a gate above stops this one. */
    context?: StatusContext;
    /**
     * 'row': one setting's layout (SettingRow, Edit dashboard › Settings): the name, then the notes on the
     * left, the On / Off choice on the right. Otherwise the dialogs' fieldset: the name, the choice, the notes.
     */
    layout?: 'fieldset' | 'row';
    /**
     * A tile not on a dashboard yet (a Discovery result's Edit…): there are no levels above it to read, so the row says
     * when it will be checked instead of "can't tell".
     */
    unplaced?: boolean;
  }
  let { level, value = $bindable(), context, layout = 'fieldset', unplaced = false }: Props = $props();

  /** A tile not on a dashboard yet: when its check runs (the gates it will be under aren't known until it is added). */
  const UNPLACED_WORDS = `It is checked once the tile is added, unless status checks are Off ${gatePlace('global', undefined)} or for the dashboard, tab or folder it goes into.`;

  const uid = `status-checks-${Math.random().toString(36).slice(2, 9)}`;
  const isTile = $derived(level === 'tile');
  const choices = $derived<[string, string][]>(
    isTile ? [['on', 'On'], ['off', 'Off']] : [['enabled', 'On'], ['disabled', 'Off']]
  );
  const legend = $derived(isTile ? 'Status check' : `Status checks for tiles in this ${level}`);

  // The tile row only needs the gates above while it is On; a gate row always says what is above it.
  const needsGates = $derived(!isTile || value === 'on');
  const local = $derived(
    context && needsGates ? gatesAbove(null, context.tab, context.folders, level === 'dashboard') : undefined
  );
  const needsBase = $derived(!!context && needsGates && local === undefined);

  let baseState = $state<BaseState | null>(null);
  $effect(() => {
    if (!needsBase || !context) {
      baseState = null;
      return;
    }
    return statusBaseFor(context.dashboardId).subscribe((s) => (baseState = s));
  });

  /** The gate above that stops this level: null = none, undefined = not known yet. */
  const block = $derived.by<Block | null | undefined>(() => {
    if (!context || !needsGates) return undefined;
    if (local !== undefined) return local;
    if (baseState?.state !== 'ok') return undefined;
    // While editing this dashboard its own gate is the draft's (Edit dashboard › Settings puts it
    // there, as tabs and folders); the stored one is only the global's companion until Save.
    const s = $session;
    const base = s && s.dashboardId === context.dashboardId
      ? dashboardBase(context.dashboardId, (s.draft.settings as { statusChecksEnabled?: unknown } | undefined)?.statusChecksEnabled, baseState.base.global)
      : baseState.base;
    return gatesAbove(base, context.tab, context.folders, level === 'dashboard');
  });

  function blockText(b: Block): string {
    const name = context ? contextGateName(context, b) : undefined;
    const place = gatePlace(b.source, name);
    return isTile
      ? `Not checked: status checks are Off ${place}`
      : `Status checks are Off ${place}, so this setting has no effect`;
  }

  const baseError = $derived(needsBase && baseState?.state === 'error' ? baseState.message : null);
  const pending = $derived(!!context && needsGates && block === undefined && !baseError);
  // A note to show in the row layout (no empty notes area, so no gap under the explanation).
  const hasNote = $derived(value === 'invalid' || !!baseError || pending || !!block || (!context && needsGates));
</script>

{#snippet choiceList()}
  <div class="choices">
    {#each choices as [v, label] (v)}
      <label class="choice">
        <input type="radio" name={uid} value={v} checked={value === v} onchange={() => (value = v as typeof value)} />
        {label}
      </label>
    {/each}
  </div>
{/snippet}

{#snippet gateHint()}No tile in this {level} is checked, whatever its own setting.{/snippet}

<!-- note: '' in the fieldset; 'setting-note' in a setting row, where the gate's line is the row's explanation. -->
{#snippet notesList(note: string)}
  {#if value === 'invalid'}
    <p class="row-text warn {note}" role="alert">
      {#if isTile}
        This setting can't be read, so this tile is not checked. Choose On or Off to fix it.
      {:else}
        <!-- Only a dashboard's own gate (read from Edit dashboard › Settings) can be unreadable; a tab's or
             folder's is a yes/no the server sends. -->
        This setting can't be read, so it is treated as On. Choose On or Off to fix it.
      {/if}
    </p>
  {/if}
  {#if !isTile && value === 'disabled' && !note}
    <p class="row-text" data-testid="status-gate-hint">{@render gateHint()}</p>
  {/if}
  {#if baseError}
    <p class="row-text warn {note}" role="alert">
      Couldn't check whether status checks are On above this {level}: {baseError}
      <ActionButton action="retry" small class="retry-btn" onclick={() => context && refreshStatusBase(context.dashboardId)} />
    </p>
  {:else if pending}
    <p class="row-text pending" aria-live="polite">Checking…</p>
  {:else if block}
    <p class="row-text warn {note}" aria-live="polite" data-testid="status-blocked">{blockText(block)}</p>
  {:else if !context && needsGates && unplaced}
    <p class="row-text {note}" data-testid="status-unplaced">{UNPLACED_WORDS}</p>
  {:else if !context && needsGates}
    <p class="row-text warn {note}">Can't tell whether status checks are On above this {level}.</p>
  {/if}
{/snippet}

{#snippet rowHint()}<span data-testid="status-gate-hint">{@render gateHint()}</span>{/snippet}

{#snippet rowNotes()}<div class="status-checks row-notes" data-level={level}>{@render notesList('setting-note')}</div>{/snippet}

{#if layout === 'row'}
  <SettingRow groupLabelledby={`${uid}-name`} testid="status-checks-row" desc={!isTile && value === 'disabled' ? rowHint : undefined} notes={hasNote ? rowNotes : undefined}>
    {#snippet name()}<span id={`${uid}-name`}>{legend}</span>{/snippet}

    {#snippet control()}{@render choiceList()}{/snippet}
  </SettingRow>
{:else}
<fieldset class="status-checks" data-level={level}>
  <legend>{legend}</legend>
{@render choiceList()}
{@render notesList('')}
</fieldset>
{/if}

<style>
  .status-checks {
    border: none;
    padding: 0;
    margin: 0;
    display: flex;
    flex-direction: column;
    gap: 0.4rem;
  }
  legend {
    padding: 0;
    margin-bottom: 0.4rem;
  }
  .choices {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 0.9rem;
  }
  .choice {
    display: flex;
    align-items: center;
    gap: 0.3rem;
    color: var(--text-primary);
    cursor: pointer;
  }
  .row-text :global(.retry-btn) {
    margin-left: 0.5rem;
  }
  .row-text {
    margin: 0;
    color: var(--text-secondary);
    font-size: var(--font-small);
  }
  .row-text.pending {
    font-style: italic;
  }
  .row-text.warn {
    color: var(--color-warning-text);
  }
  /* In a setting row: the notes under the name; a warning in the shared note look (SettingRow .setting-note). */
  .row-notes {
    gap: 0;
  }
  .row-notes .row-text.pending {
    margin: 0 0 0.5rem;
  }
  .row-text.warn.setting-note {
    color: var(--text-primary);
  }
</style>
