<script lang="ts">
  import { settingLabel } from '$lib/settings/globalGroups';
  /**
   * The dashboard's own settings (overrides of the global ones), the dashboard dialog's Settings
   * section. Every row is per dashboard (stored in the dashboard's `settings`).
   *
   * They start from `overrides`: the draft's in edit mode, the stored dashboard's from Settings ›
   * Dashboards, so they are read at the same revision as the rest of the dialog (the dialog refuses a
   * Save once that has moved on). The server is asked only for what each setting is without an
   * override (`inherited`).
   *
   * The dialog takes `changes()` (only the changed settings) with the rest: in edit mode into the
   * draft, so the toolbar's Save, Undo and Discard cover them; from Settings › Dashboards in the
   * dialog's one revision-checked save.
   */
  import { onMount } from 'svelte';
  import LoadError from '$lib/components/shared/LoadError.svelte';
  import { errorReason } from '$lib/utils/errors';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import AmountField from '$lib/components/shared/AmountField.svelte';
  import type { DashboardSettings } from '$lib/types';
  import {
    getDashboardSettings,
    listSettings,
    type SettingDef,
    type SettingsChanges,
    MigrationFailedError,
    type EffectiveDashboardSettings
  } from '$lib/utils/api';
  import { migrationFailure } from '$lib/stores/config';
  import StatusCheckSetting from '../editor/StatusCheckSetting.svelte';
  import { contextForTab, gateSetting, type GateSetting } from '$lib/editor/statusChecks';
  import { unitText, withUnit, parseAmount, zeroOffOnAmount, amountProblem, numberWidth, type UnitWord } from '$lib/settings/units';
  import SettingRow from '$lib/components/shared/SettingRow.svelte';

  interface Props {
    dashboardId: string;
    /** The overrides the section starts from (the draft's, or the stored dashboard's); absent: the server's. */
    overrides?: unknown;
    /** Out: an overridden number field holds no valid number (the dialog disables Save). */
    invalid?: boolean;
    /** Out: the settings couldn't be loaded (the dialog marks the Settings section). */
    loadFailed?: boolean;
    /**
     * In and out: Admin only (Task 93). Not one of the overrides: the dashboard's own `adminOnly`, which the
     * dialog saves with the name and address. Shown whether or not the settings load.
     */
    adminOnly?: boolean;
  }

  let {
    dashboardId, overrides, invalid = $bindable(false), loadFailed = $bindable(false), adminOnly = $bindable(false)
  }: Props = $props();

  type Key = Exclude<keyof DashboardSettings, 'statusChecksEnabled'>;
  type Value = string | number | boolean;
  type Kind = 'bool' | 'int';

  // `unit` is shown after the box. `zeroOff`: 0 means off, so it is a tick box that turns it on, and
  // the amount (at least 1) shows only when ticked; unticked is stored as 0.
  // `globalKey`: the row needs its global setting to be edited (its amount is offered and bounded by it). `defKey`:
  // the global setting it overrides, whose largest value sizes the amount box as on Global settings (numberWidth).
  type Row = { key: Key; label: string; kind: Kind; min?: number; unit?: UnitWord; zeroOff?: boolean; globalKey?: string; defKey: string };
  const ROWS: Row[] = [
    // Each row's label is its global setting's (SETTING_LABELS): one name for one setting.
    { key: 'statusCheckIntervalMinutes', label: settingLabel('status.check_interval_minutes'), kind: 'int', min: 1, unit: 'minute', defKey: 'status.check_interval_minutes' },
    { key: 'statusCheckTimeoutSeconds', label: settingLabel('status.check_timeout_seconds'), kind: 'int', min: 1, unit: 'second', defKey: 'status.check_timeout_seconds' },
    { key: 'editIdleTimeoutMinutes', label: settingLabel('editmode.idle_timeout_minutes'), kind: 'int', min: 0, unit: 'minute', zeroOff: true, globalKey: 'editmode.idle_timeout_minutes', defKey: 'editmode.idle_timeout_minutes' },
    { key: 'animatedFolderBackgrounds', label: settingLabel('folders.animated_backgrounds'), kind: 'bool', defKey: 'folders.animated_backgrounds' }
  ];

  let loading = $state(true);
  let loadError = $state<string | null>(null);

  let original = $state<DashboardSettings | null>(null);
  let effective = $state<EffectiveDashboardSettings | null>(null);
  let enabled = $state<Record<string, boolean>>({});
  let values = $state<Record<string, Value>>({});
  // A number row's box, exactly as typed (AmountField): it is checked as text and turned into a number
  // only when it is a plain whole number; anything else is refused with the range, never rewritten.
  let texts = $state<Record<string, string>>({});
  const textOf = (v: Value) => (typeof v === 'number' && !Number.isNaN(v) ? String(v) : '');
  function typed(key: string, t: string) {
    texts[key] = t;
    values[key] = /^\d+$/.test(t.trim()) ? Number(t.trim()) : NaN;
  }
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
      texts = Object.fromEntries(ROWS.filter((r) => r.kind === 'int').map((r) => [r.key, textOf(vals[r.key])]));
      tickedRows = Object.fromEntries(ROWS.filter((r) => r.zeroOff).map((r) => [r.key, Number(vals[r.key]) > 0]));
      originalGate = gateSetting(original.statusChecksEnabled);
      gate = originalGate;
    } catch (e) {
      if (e instanceof MigrationFailedError) migrationFailure.set(e.detail);
      loadError = errorReason(e);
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
      texts[r.key] = textOf(values[r.key]);
    } else {
      const v = values[r.key];
      if (typeof v === 'number' && v > 0) lastAmount[r.key] = v;
      values[r.key] = 0;
    }
  }

  // An overridden number field must hold a whole number >= its minimum.
  function rowProblem(r: Row): string | null {
    if (r.kind !== 'int' || !enabled[r.key] || blocked(r)) return null;
    // The text as typed, never a number read out of it ("1e2" is refused, not taken as 100).
    const t = texts[r.key] ?? '';
    if (r.zeroOff && !isOn(r)) return null; // unticked: off
    if (r.zeroOff) {
      const p = parseAmount(t, { max: globalOf(r)?.max });
      return p.ok ? null : `${p.error}.`;
    }
    return amountProblem(t, { min: r.min ?? 0, unit: r.unit ? `${r.unit}s` : undefined });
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
      if (row.kind === 'int') texts[key] = textOf(values[key]);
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

</script>

<!-- Every setting here is one SettingRow, the layout of Settings › Global settings (rulebook "One setting's layout"):
     the name and its explanation on the left, the control on the right. -->
<SettingRow descId="hint-adminOnly" setting="adminOnly">
  {#snippet name()}<label for="dash-admin-only" id="lbl-adminOnly">Admin only</label>{/snippet}
  {#snippet desc()}Hidden from anyone not signed in.{/snippet}
  {#snippet control()}
    <label class="bool-toggle">
      <input
        id="dash-admin-only"
        type="checkbox"
        aria-labelledby="lbl-adminOnly"
        aria-describedby="hint-adminOnly"
        checked={adminOnly}
        onchange={(e) => (adminOnly = e.currentTarget.checked)}
      />
      {adminOnly ? 'On' : 'Off'}
    </label>
  {/snippet}
</SettingRow>

{#if loading}
  <p class="muted">Loading…</p>
{:else if loadError}
  <LoadError what="this dashboard's settings" error={loadError} onretry={load} />
{:else if effective}
  <StatusCheckSetting level="dashboard" layout="row" bind:value={gate} context={gateContext} />
  <p class="hint">Each setting below follows Settings › Global settings unless you tick "Different for this dashboard".</p>
  {#each ROWS as row (row.key)}
    <!-- The override fits the pattern in the control's place: the "Different for this dashboard" tick on top and,
         once ticked, the row's own control under it, as on Global settings. "Global setting: …" is the explanation;
         Use the global setting sits in the buttons' column, where Global settings has Reset to default. -->
    <SettingRow setting={row.key} descId={`global-${row.key}`}>
      {#snippet name()}<span id={`lbl-${row.key}`}>{row.label}</span>{/snippet}
      {#snippet desc()}<span class="inherited">Global setting: {display(row, effective?.[row.key])}</span>{/snippet}
      {#snippet control()}
        <label class="bool-toggle override-toggle">
          <input
            type="checkbox"
            checked={enabled[row.key]}
            aria-label={`Different for this dashboard: ${row.label}`}
            disabled={blocked(row)}
            onchange={(e) => toggle(row.key, e.currentTarget.checked)}
          />
          Different for this dashboard
        </label>
        {#if blocked(row)}
          <p class="field-error blocked" role="alert">
            Couldn't load the global settings this one is based on ({globalsError}), so it can't be changed here now.
            <ActionButton action="retry" small onclick={loadGlobals} />
          </p>
        {:else if enabled[row.key] && row.kind === 'bool'}
          <!-- On/off as everywhere else: the checkbox with the On/Off word beside it. -->
          <label class="bool-toggle">
            <input
              type="checkbox"
              aria-labelledby={`lbl-${row.key}`}
              checked={values[row.key] === true}
              onchange={(e) => (values[row.key] = e.currentTarget.checked)}
            />
            {values[row.key] === true ? 'On' : 'Off'}
          </label>
        {:else if enabled[row.key]}
          <div class={row.zeroOff ? 'zero-off' : 'amount'}>
            {#if row.zeroOff}
              <label class="bool-toggle">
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
              <AmountField
                id={`amount-${row.key}`}
                value={texts[row.key] ?? ''}
                width={numberWidth(globalDefs[row.defKey])}
                unit={row.unit ? unitText(row.unit, values[row.key]) : undefined}
                ariaLabelledby={`lbl-${row.key}`}
                error={rowProblem(row)}
                oninput={(t) => typed(row.key, t)}
              />
            {/if}
          </div>
        {/if}
      {/snippet}
      {#snippet actions()}
        <Button
          variant="secondary"
          size="small"
          class="use-global"
          disabled={!enabled[row.key] || blocked(row)}
          ariaLabel={`Use the global setting: ${row.label}`}
          onclick={() => toggle(row.key, false)}
        >
          Use the global setting
        </Button>
      {/snippet}
    </SettingRow>
  {/each}

{/if}

<style>
  .hint { margin: 0.25rem 0 0; }
  .override-toggle { font-size: var(--font-small); }
  .blocked { margin: 0; }
</style>
