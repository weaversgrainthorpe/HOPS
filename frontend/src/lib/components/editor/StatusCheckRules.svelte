<script lang="ts">
  // A tile's three optional status-check rules: its own timeout, which answers count as up, and
  // text the page must contain. Saved with the dialog. An SSH tile has only the timeout (the other
  // two are about web answers). `valid` reports whether every shown field is acceptable.
  import { parseUpCodes } from '$lib/editor/upCodes';
  import { unitText } from '$lib/settings/units';

  interface Props {
    ssh: boolean;
    timeoutSeconds: string;
    upMode: 'normal' | 'custom';
    upCodes: string;
    mustContain: string;
    valid?: boolean;
  }
  let {
    ssh, timeoutSeconds = $bindable(), upMode = $bindable(), upCodes = $bindable(), mustContain = $bindable(),
    valid = $bindable(true)
  }: Props = $props();

  const uid = `status-rules-${Math.random().toString(36).slice(2, 9)}`;

  const timeoutError = $derived.by<string | null>(() => {
    const t = timeoutSeconds.trim();
    if (t === '') return null;
    return /^[0-9]{1,3}$/.test(t) && Number(t) >= 1 && Number(t) <= 60
      ? null
      : 'Enter a whole number of seconds from 1 to 60';
  });
  const codesError = $derived.by<string | null>(() => {
    if (ssh || upMode !== 'custom') return null;
    const r = parseUpCodes(upCodes);
    return r.ok ? null : r.error.charAt(0).toUpperCase() + r.error.slice(1);
  });
  const mustError = $derived.by<string | null>(() => {
    if (ssh || mustContain === '') return null;
    if (mustContain.trim() === '') return 'Enter some text, or clear the box';
    if (mustContain.trim().length > 200) return 'Use 200 characters or fewer';
    return null;
  });
  $effect(() => {
    valid = !timeoutError && !codesError && !mustError;
  });
</script>

<div class="rules">
  <div class="field">
    <label for="{uid}-timeout">Timeout for this tile</label>
    <span class="with-unit">
      <input id="{uid}-timeout" type="text" inputmode="numeric" bind:value={timeoutSeconds}
        aria-invalid={timeoutError ? 'true' : undefined}
        aria-describedby="{timeoutError ? `${uid}-timeout-err` : `${uid}-timeout-hint`} {uid}-timeout-unit" />
      <span class="setting-unit" id="{uid}-timeout-unit">{unitText('second', timeoutSeconds.trim())}</span>
    </span>
    {#if timeoutError}
      <p id="{uid}-timeout-err" class="field-error" role="alert">{timeoutError}</p>
    {:else}
      <small id="{uid}-timeout-hint" class="hint">Leave empty to use the dashboard's timeout</small>
    {/if}
  </div>

  {#if !ssh}
    <fieldset class="field">
      <legend>Counts as up</legend>
      <label class="choice">
        <input type="radio" name="{uid}-up" value="normal" checked={upMode === 'normal'} onchange={() => (upMode = 'normal')} />
        Normal (any working answer, including one that asks for a sign-in)
      </label>
      <label class="choice">
        <input type="radio" name="{uid}-up" value="custom" checked={upMode === 'custom'} onchange={() => (upMode = 'custom')} />
        Only these answer codes
      </label>
      {#if upMode === 'custom'}
        <input type="text" placeholder="e.g. 200-299, 404" aria-label="Answers that count as up" bind:value={upCodes}
          aria-invalid={codesError ? 'true' : undefined} aria-describedby={codesError ? `${uid}-codes-err` : undefined} />
        <small class="codes-hint">Web answer codes: 200–299 means OK, 401/403 asks for a sign-in, 404 means not found.</small>
        {#if codesError}
          <p id="{uid}-codes-err" class="field-error" role="alert">{codesError}</p>
        {/if}
      {/if}
    </fieldset>

    <div class="field">
      <label for="{uid}-must">Page must contain</label>
      <input id="{uid}-must" type="text" bind:value={mustContain}
        aria-invalid={mustError ? 'true' : undefined}
        aria-describedby={mustError ? `${uid}-must-err` : `${uid}-must-hint`} />
      {#if mustError}
        <p id="{uid}-must-err" class="field-error" role="alert">{mustError}</p>
      {:else}
        <small id="{uid}-must-hint" class="hint">Exact text, any capitals. Looks in the first 256 KB of the page.</small>
      {/if}
    </div>
  {/if}
</div>

<style>
  .rules { display: flex; flex-direction: column; gap: 0.8rem; margin-top: 0.6rem; }
  .field { display: flex; flex-direction: column; gap: 0.3rem; border: none; padding: 0; margin: 0; }
  label, legend { font-size: 0.875rem; font-weight: 500; color: var(--text-primary); padding: 0; }
  .choice { display: flex; align-items: center; gap: 0.3rem; font-weight: 400; cursor: pointer; }
  .hint { color: var(--text-secondary); font-size: 0.8rem; }
  .with-unit { display: inline-flex; align-items: center; gap: 0.5rem; }
  .field-error { margin: 0; color: var(--color-error-text); font-size: 0.85rem; }
</style>
