<script lang="ts">
  /**
   * The dashboard's own settings (overrides of the global ones), the dashboard dialog's Settings
   * section. Every row is per dashboard (stored in the dashboard's `settings`).
   *
   * They start from `overrides`: the draft's in edit mode, the stored dashboard's from Settings ›
   * Dashboards, so they are read at the same revision as the rest of the dialog (the dialog refuses a
   * Save once that has moved on). The server is asked only for what each setting is without an
   * override (`inherited`).
   *
   * Edit mode: the dialog takes `changes()` into the draft with the rest, so the toolbar's Save, Undo
   * and Discard cover them. Settings › Dashboards: the dialog calls `save()` first on its Save, and
   * only a changed setting is sent.
   */
  import { onMount } from 'svelte';
  import type { DashboardSettings } from '$lib/types';
  import {
    getDashboardSettings,
    listSettings,
    type SettingDef,
    type SettingsChanges,
    ConflictError,
    MigrationFailedError,
    type EffectiveDashboardSettings
  } from '$lib/utils/api';
  import { saveDashboardSettingsChanges, migrationFailure } from '$lib/stores/config';
  import StatusCheckSetting from '../editor/StatusCheckSetting.svelte';
  import { contextForTab, gateSetting, type GateSetting } from '$lib/editor/statusChecks';
  import { unitText, withUnit, parseAmount, zeroOffOnAmount, type UnitWord } from '$lib/settings/units';

  interface Props {
    dashboardId: string;
    /** The overrides the section starts from (the draft's, or the stored dashboard's); absent: the server's. */
    overrides?: unknown;
    /** Out: an overridden number field holds no valid number (the dialog disables Save). */
    invalid?: boolean;
    /** Out: the settings couldn't be loaded (the dialog marks the Settings section). */
    loadFailed?: boolean;
  }

  let { dashboardId, overrides, invalid = $bindable(false), loadFailed = $bindable(false) }: Props = $props();

  type Key = Exclude<keyof DashboardSettings, 'statusChecksEnabled'>;
  type Value = string | number | boolean;
  type Kind = 'bool' | 'int';

  // `unit` is shown after the box. `zeroOff`: 0 means off, so it is a tick box that turns it on, and
  // the amount (at least 1) shows only when ticked; unticked is stored as 0.
  type Row = { key: Key; label: string; kind: Kind; min?: number; unit?: UnitWord; zeroOff?: boolean; globalKey?: string };
  const ROWS: Row[] = [
    { key: 'statusCheckIntervalMinutes', label: 'Check interval', kind: 'int', min: 1, unit: 'minute' },
    { key: 'statusCheckTimeoutSeconds', label: 'Check timeout', kind: 'int', min: 1, unit: 'second' },
    { key: 'editIdleTimeoutMinutes', label: 'Edit mode idle timeout', kind: 'int', min: 0, unit: 'minute', zeroOff: true, globalKey: 'editmode.idle_timeout_minutes' },
    { key: 'animatedFolderBackgrounds', label: 'Animated folder backgrounds', kind: 'bool' }
  ];

  let loading = $state(true);
  let loadError = $state<string | null>(null);
  let saveError = $state<string | null>(null);
  let saving = $state(false);

  let original = $state<DashboardSettings | null>(null);
  let effective = $state<EffectiveDashboardSettings | null>(null);
  let enabled = $state<Record<string, boolean>>({});
  let values = $state<Record<string, Value>>({});
  // The dashboard's status-check gate: Enabled / Disabled, not an override of the global setting.
  let gate = $state<GateSetting>('enabled');
  let originalGate: GateSetting = 'enabled';
  const gateContext = $derived(contextForTab({ id: dashboardId, name: '' }));

  function normalize(kind: Kind, v: unknown): Value {
    if (kind === 'bool') return v === true || v === 'true';
    if (kind === 'int') return Number(v);
    return String(v);
  }

  async function load() {
    loading = true;
    loadError = null;
    try {
      const resp = await getDashboardSettings(dashboardId);
      // The values this dialog started from; every key present (null = inherit).
      const from = (overrides && typeof overrides === 'object' ? overrides : resp.overrides) as Record<string, unknown>;
      original = Object.fromEntries(
        [...ROWS.map((r) => r.key), 'statusChecksEnabled'].map((k) => [k, from[k] ?? null])
      ) as unknown as DashboardSettings;
      // A row without an override shows (and, ticked, starts from) the value it inherits.
      effective = resp.inherited ?? resp.effective;
      const en: Record<string, boolean> = {};
      const vals: Record<string, Value> = {};
      for (const r of ROWS) {
        const o = original[r.key];
        en[r.key] = o !== null && o !== undefined;
        vals[r.key] = normalize(r.kind, en[r.key] ? o : resp.effective[r.key]);
      }
      enabled = en;
      values = vals;
      tickedRows = Object.fromEntries(ROWS.filter((r) => r.zeroOff).map((r) => [r.key, Number(vals[r.key]) > 0]));
      originalGate = gateSetting(original.statusChecksEnabled);
      gate = originalGate;
    } catch (e) {
      if (e instanceof MigrationFailedError) migrationFailure.set(e.detail);
      loadError = e instanceof Error ? e.message : 'Failed to load dashboard settings';
    } finally {
      loading = false;
    }
  }

  // The global settings: a tick-box row offers and bounds its amount by its global setting, as the global page does
  // (one rule: lib/settings/units.ts). Loaded apart: if they can't be, only the row that needs them says so and is
  // disabled; the rest of the section keeps working.
  let globalsError = $state<string | null>(null);
  async function loadGlobals() {
    globalsError = null;
    try {
      const globals = await listSettings();
      globalDefs = Object.fromEntries(globals.settings.map((g) => [g.key, g]));
    } catch (e) {
      globalsError = e instanceof Error && e.message ? e.message : 'unknown error';
    }
  }
  const blocked = (r: Row) => !!r.globalKey && globalsError !== null;

  onMount(() => {
    void load();
    void loadGlobals();
  });

  function display(r: Row, v: unknown): string {
    if (r.kind === 'bool') return v === true || v === 'true' ? 'On' : 'Off';
    if (r.zeroOff && Number(v) === 0) return 'Off';
    return r.unit ? withUnit(r.unit, Number(v)) : String(v);
  }

  // A tick-box row's amount while it is unticked, so ticking it again brings it back; with nothing to
  // bring back, the global value if that is on, else the global setting's own default (zeroOffOnAmount).
  let lastAmount = $state<Record<string, number>>({});
  let globalDefs = $state<Record<string, SettingDef>>({});
  const globalOf = (r: Row): SettingDef | undefined => (r.globalKey ? globalDefs[r.globalKey] : undefined);
  // Whether a tick-box row is ticked (its amount box showing): apart from the value, so typing 0 into
  // the amount stays a refused amount instead of silently switching the row off.
  let tickedRows = $state<Record<string, boolean>>({});
  const isOn = (r: Row) => tickedRows[r.key] ?? Number(values[r.key]) > 0;
  function tickRow(r: Row, ticked: boolean) {
    tickedRows[r.key] = ticked;
    if (ticked) {
      const g = globalOf(r);
      values[r.key] = zeroOffOnAmount(g ?? { default: '0' }, lastAmount[r.key] > 0 ? lastAmount[r.key] : effective?.[r.key]);
    } else {
      const v = values[r.key];
      if (typeof v === 'number' && v > 0) lastAmount[r.key] = v;
      values[r.key] = 0;
    }
  }

  // An overridden number field must hold a whole number >= its minimum.
  function rowProblem(r: Row): string | null {
    if (r.kind !== 'int' || !enabled[r.key] || blocked(r)) return null;
    const v = values[r.key];
    if (r.zeroOff && !isOn(r)) return null; // unticked: off
    if (r.zeroOff) {
      const p = parseAmount(Number.isNaN(v) ? '' : v, { max: globalOf(r)?.max });
      return p.ok ? null : `${p.error}.`;
    }
    const min = r.min ?? 0;
    if (typeof v !== 'number' || !Number.isInteger(v) || v < min) {
      return `Enter a whole number of at least ${min}.`;
    }
    return null;
  }
  let hasInvalid = $derived(ROWS.some((r) => rowProblem(r) !== null));
  $effect(() => {
    invalid = hasInvalid;
  });
  $effect(() => {
    loadFailed = loadError !== null;
  });

  function toggle(key: Key, on: boolean) {
    enabled[key] = on;
    if (on && effective) {
      const row = ROWS.find((r) => r.key === key)!;
      values[key] = normalize(row.kind, effective[key]);
      if (row.zeroOff) tickedRows[key] = Number(values[key]) > 0;
    }
  }

  // Only changed keys: a value for a newly-set/edited override, an explicit
  // null for a reset. Untouched keys are absent (server merge semantics).
  function buildChanges(): Partial<Record<keyof DashboardSettings, Value | null>> {
    const changes: Partial<Record<keyof DashboardSettings, Value | null>> = {};
    if (!original) return changes;
    // Disabled is stored as false; Enabled removes the override. An unchanged (or invalid) value is kept.
    if (gate !== originalGate && gate !== 'invalid') changes.statusChecksEnabled = gate === 'disabled' ? false : null;
    for (const r of ROWS) {
      if (blocked(r)) continue; // can't be edited while its global setting is unknown: left as it is
      const before = original[r.key];
      const wasSet = before !== null && before !== undefined;
      if (!enabled[r.key]) {
        if (wasSet) changes[r.key] = null;
      } else if (!wasSet || normalize(r.kind, before) !== values[r.key]) {
        changes[r.key] = values[r.key];
      }
    }
    return changes;
  }

  /**
   * Edit mode: the changed settings for the draft (absent key = unchanged, null = inherit), or null
   * when a row holds a value that can't be kept (shown at the row). Not loaded: nothing changed.
   */
  export function changes(): SettingsChanges | null {
    if (!original) return {};
    if (hasInvalid) return null;
    return buildChanges();
  }

  /** True when Save would send something (a setting was changed). */
  export function hasChanges(): boolean {
    return Object.keys(buildChanges()).length > 0;
  }

  /**
   * Save the changed settings (none changed: nothing is sent). Returns true when there is nothing
   * left to save, false on a failure, which is shown here. Not loaded (still loading, or the load
   * failed, shown here): there is nothing this section can save, so true.
   */
  export async function save(): Promise<boolean> {
    if (!original || saving) return !saving;
    if (hasInvalid) return false;
    saveError = null;
    const changes = buildChanges();
    if (Object.keys(changes).length === 0) return true;
    saving = true;
    try {
      // Revision-checked against the store's revision (not the one fetched
      // above), so a stale page gets a 409 instead of being fast-forwarded.
      // The store raises the conflict banner / migration page itself, and
      // refreshes the status-check base after a save.
      await saveDashboardSettingsChanges(dashboardId, changes);
      // Saved: this is the new baseline, so a retried dialog Save never resends it.
      const next = { ...original };
      for (const r of ROWS) (next as Record<string, unknown>)[r.key] = enabled[r.key] ? values[r.key] : null;
      if ('statusChecksEnabled' in changes) {
        next.statusChecksEnabled = changes.statusChecksEnabled as boolean | null;
        originalGate = gate;
      }
      original = next;
      return true;
    } catch (e) {
      if (e instanceof ConflictError) {
        saveError = 'Not saved — this dashboard was changed somewhere else. Close this dialog and reload to see the latest settings.';
      } else if (e instanceof MigrationFailedError) {
        saveError = 'Not saved — the configuration failed to migrate. ' + e.message;
      } else {
        saveError = e instanceof Error ? e.message : 'Failed to save settings';
      }
      return false;
    } finally {
      saving = false;
    }
  }
</script>

{#if loading}
  <p class="hint">Loading settings…</p>
{:else if loadError}
  <div class="error-box" role="alert">
    Couldn't load this dashboard's settings: {loadError}
  </div>
  <div class="retry-row">
    <button type="button" class="btn-secondary" onclick={load}>Retry</button>
  </div>
{:else if effective}
  <div class="row gate-row">
    <StatusCheckSetting level="dashboard" bind:value={gate} context={gateContext} />
  </div>
  <p class="hint">Each setting below inherits the global value unless you override it for this dashboard.</p>
  {#each ROWS as row (row.key)}
    <div class="row">
      <div class="row-head">
        <span class="row-label" id={`lbl-${row.key}`}>{row.label}</span>
        <label class="override-toggle">
          <input
            type="checkbox"
            checked={enabled[row.key]}
            aria-label={`Override for this dashboard: ${row.label}`}
            disabled={blocked(row)}
            onchange={(e) => toggle(row.key, e.currentTarget.checked)}
          />
          Override for this dashboard
        </label>
      </div>
      <div class="row-body">
        {#if blocked(row)}
          <span class="row-error" role="alert">
            Couldn't load the global settings this one is based on ({globalsError}), so it can't be changed here now.
            <button type="button" class="reset-btn" onclick={loadGlobals}>Retry</button>
          </span>
        {:else if !enabled[row.key]}
          <span class="inherited">Inherited: {display(row, effective[row.key])}</span>
        {:else if row.kind === 'bool'}
          <input
            type="checkbox"
            aria-labelledby={`lbl-${row.key}`}
            checked={values[row.key] === true}
            onchange={(e) => (values[row.key] = e.currentTarget.checked)}
          />
        {:else}
          {#if row.zeroOff}
            <label class="tick">
              <input
                type="checkbox"
                aria-label={`${row.label}: ${isOn(row) ? 'On' : 'Off'}`}
                checked={isOn(row)}
                onchange={(e) => tickRow(row, e.currentTarget.checked)}
              />
              {isOn(row) ? 'On' : 'Off'}
            </label>
          {/if}
          {#if !row.zeroOff || isOn(row)}
            <input
              type="number"
              step="1"
              min={row.zeroOff ? 1 : row.min}
              aria-labelledby={`lbl-${row.key}`}
              aria-describedby={row.unit ? `unit-${row.key}` : undefined}
              value={values[row.key]}
              oninput={(e) => (values[row.key] = e.currentTarget.value.trim() === '' ? NaN : Number(e.currentTarget.value))}
            />
            {#if row.unit}<span class="setting-unit" id={`unit-${row.key}`}>{unitText(row.unit, values[row.key])}</span>{/if}
          {/if}
        {/if}
        <button
          type="button"
          class="reset-btn"
          disabled={!enabled[row.key] || blocked(row)}
          aria-label={`Reset to inherit: ${row.label}`}
          onclick={() => toggle(row.key, false)}
        >
          Reset to inherit
        </button>
      </div>
      {#if rowProblem(row)}
        <small class="row-error" role="alert">{rowProblem(row)}</small>
      {/if}
    </div>
  {/each}

  {#if saveError}
    <div class="error-box" role="alert">{saveError}</div>
  {/if}
{/if}

<style>
  .hint { color: var(--text-secondary); font-size: 0.875rem; margin: 1rem 0 0.25rem; }
  .gate-row { padding-top: 0; }
  .row { padding: 0.75rem 0; border-bottom: 1px solid var(--border); }
  .row-head { display: flex; justify-content: space-between; align-items: center; gap: 1rem; flex-wrap: wrap; }
  .row-label { font-weight: 500; color: var(--text-primary); }
  .override-toggle { display: flex; align-items: center; gap: 0.4rem; font-size: 0.8rem; color: var(--text-secondary); cursor: pointer; }
  .row-body { display: flex; align-items: center; gap: 0.75rem; margin-top: 0.5rem; min-height: 2rem; }
  .tick { display: inline-flex; align-items: center; gap: 0.4rem; font-size: 0.875rem; color: var(--text-primary); }
  .inherited { color: var(--text-secondary); font-size: 0.875rem; flex: 1; }
  .row-body input[type='number'] {
    padding: 0.5rem;
    border: 1px solid var(--border);
    border-radius: 0.375rem;
    background: var(--bg-secondary);
    color: var(--text-primary);
    flex: 1;
  }
  .reset-btn {
    margin-left: auto;
    background: none;
    border: 1px solid var(--border);
    color: var(--text-secondary);
    border-radius: 0.375rem;
    padding: 0.25rem 0.6rem;
    font-size: 0.8rem;
    cursor: pointer;
  }
  .reset-btn:disabled { opacity: 0.4; cursor: default; }
  .row-error { display: block; margin-top: 0.25rem; color: var(--error, #c0392b); font-size: 0.8rem; }
  .retry-row { display: flex; justify-content: flex-end; margin-top: 1rem; }
  .retry-row button { padding: 0.5rem 1rem; border: none; border-radius: 0.375rem; cursor: pointer; }
  .error-box {
    margin: 1rem 0 0;
    padding: 0.75rem 1rem;
    border: 1px solid var(--error, #c0392b);
    border-radius: 0.5rem;
    color: var(--error, #c0392b);
    font-size: 0.875rem;
  }
</style>
