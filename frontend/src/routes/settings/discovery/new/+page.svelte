<script lang="ts">
  import { formatCount } from '$lib/utils/formatCount';
  import BackLink from '$lib/components/shared/BackLink.svelte';
  import ActionButton from '$lib/components/shared/ActionButton.svelte';
  import { errorReason, withLead } from '$lib/utils/errors';
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import Icon from '@iconify/svelte';
  import Button from '$lib/components/shared/Button.svelte';
  import { isAuthenticated, waitForAuthChecked } from '$lib/stores/auth';
  import { toast } from '$lib/stores/toast';
  import { createScan, FieldError, listSettings, suggestDiscoveryCIDR } from '$lib/utils/api';
  import { DOMAIN_HELP, DOMAIN_KEY, DOMAIN_PLACEHOLDER, OLD_DOMAIN_NOTE, normaliseDomain } from '$lib/settings/domainLinks';

  // Targets are chips — each chip is a CIDR ("10.0.0.0/24"), a range
  // ("10.0.0.1-50" shorthand or "10.0.0.1-10.0.0.50" full), or a single
  // IPv4. The form sends them to the server as a comma-separated string.
  let targets = $state<string[]>([]);
  let draft = $state('');
  let label = $state('');
  let intensity = $state<'passive' | 'light' | 'full'>('light');
  // Your domain for this scan (Task 140): '' for no links by name. It starts as the domain the last network
  // scan used (remembered by the server), or, on Edit & re-scan, as the scan's own. The server checks it
  // when the scan starts; a refusal is shown under the box and the scan doesn't start.
  let domain = $state('');
  let domainError = $state('');
  // The remembered domain couldn't be read: said under the box (the form still works; the box starts empty).
  let domainMemoryError = $state('');
  // Edit & re-scan of a scan from before Task 110 that had a home domain: it is now used as Your domain, and
  // the form says so (one line).
  let oldDomain = $state('');
  let domainInput = $state<HTMLInputElement | null>(null);
  let submitting = $state(false);
  let formError = $state('');

  onMount(async () => {
    await waitForAuthChecked();
    if (!$isAuthenticated) {
      goto('/settings', { replaceState: true }); // logged out: Settings asks for the password in place
      return;
    }
    // Pre-fill from URL params if present (the "Edit & re-scan" flow
    // navigates here with the previous scan's config baked in). When
    // any field is supplied via params, skip the suggest-CIDR call —
    // the admin already has a target list in mind.
    const params = page.url.searchParams;
    const targetsParam = params.get('targets');
    const intensityParam = params.get('intensity');
    const domainParam = params.get('internalDomain');
    const yourDomainParam = params.get('domain');
    const labelParam = params.get('label');
    if (targetsParam) {
      targets = targetsParam
        .split(',')
        .map((s) => {
          const parsed = parseTarget(s.trim());
          if (!parsed.body) return '';
          return parsed.exclude ? `!${parsed.body}` : parsed.body;
        })
        .filter((s) => s.length > 0);
    }
    if (intensityParam === 'passive' || intensityParam === 'light' || intensityParam === 'full') {
      intensity = intensityParam;
    }
    if (labelParam) label = labelParam;
    if (targetsParam) {
      // Edit & re-scan: the scan's own domain, carried like its other options (none stays none). A scan from
      // before Task 110 with a home domain has it put in instead.
      if (yourDomainParam) domain = normaliseDomain(yourDomainParam);
      else if (domainParam) {
        domain = normaliseDomain(domainParam);
        oldDomain = domainParam;
      }
    } else {
      void loadRememberedDomain(); // alongside the address suggestion, not before it
    }

    // Only fall back to suggesting a CIDR if the user landed here
    // without any pre-fill and we have nothing seeded. The same answer gives the gateway every scan
    // also checks (Task 116), so the count includes it; asked for either way.
    const seeded = targets.length > 0;
    try {
      const r = await suggestDiscoveryCIDR();
      const suggested = r.cidr;
      gateway = r.gateway ?? '';
      gatewayKind = r.gatewayKind ?? 'router';
      gatewayUnknown = !!r.gatewayUnknown;
      if (!seeded) {
        if (suggested) targets = [suggested];
        // Empty `suggested`: no home network found on this computer, or its addresses couldn't be read.
        // The box stays empty and the server's words say why, under it (Task 161), never a made-up range.
        else cidrProblem = r.cidrProblem || NO_GUESS;
      }
    } catch (e) {
      // The gateway can't be known either: the count says it may be one short.
      gatewayUnknown = true;
      // Don't block the form if the suggest API errored — the user
      // can still type a CIDR — but surface a non-blocking toast
      // so they understand WHY the field isn't pre-populated.
      // SESSION_EXPIRED is handled globally; skip the toast for it.
      if (!seeded && !(e instanceof Error && e.message === 'SESSION_EXPIRED')) {
        toast.warning(NO_GUESS);
        cidrProblem = NO_GUESS; // stays under the empty box after the toast fades (Task 161 fix round)
      }
    }
  });

  // The domain the last network scan used (the server remembers it), so the box starts filled with it.
  async function loadRememberedDomain() {
    domainMemoryError = '';
    try {
      const { settings } = await listSettings();
      const d = settings.find((x) => x.key === DOMAIN_KEY);
      if (!d) {
        domainMemoryError = "HOPS couldn't find the domain your last scan used. Type it if you want one; if this stays, restart HOPS.";
        return;
      }
      // Never over what was typed while it loaded.
      if (!domain) domain = d.value;
    } catch (e) {
      if (e instanceof Error && e.message === 'SESSION_EXPIRED') return;
      domainMemoryError = withLead("HOPS couldn't read the domain your last scan used", errorReason(e)) + ' Type it if you want one.';
    }
  }

  // Strip a leading `!` or `NOT ` exclusion marker — used by both the
  // chip parser and the validator. Returns `{exclude, body}` so the
  // caller can validate the IP form without the marker in the way and
  // re-apply the prefix to the chip text.
  function parseTarget(v: string): { exclude: boolean; body: string } {
    let s = v.trim();
    if (s.startsWith('!')) return { exclude: true, body: s.slice(1).trim() };
    if (/^not\s/i.test(s)) return { exclude: true, body: s.replace(/^not\s+/i, '').trim() };
    return { exclude: false, body: s };
  }

  // Permissive client-side check covering the three accepted forms.
  // The server runs strict validation on submit; this is just to gate
  // the "Add" button so the user gets a fast error before round-trip.
  function targetError(v: string): string {
    const { body } = parseTarget(v);
    const s = body;
    if (!s) return 'Enter an address to scan, e.g. 192.168.1.0/24';
    if (s.includes('/')) {
      const m = /^(\d{1,3}\.){3}\d{1,3}\/(\d{1,2})$/.exec(s);
      if (!m) return 'Write a network like 192.168.1.0/24';
      const prefix = Number(m[2]);
      if (prefix < 16 || prefix > 32) return 'That network is too big: the number after / must be 16 to 32';
      return '';
    }
    if (s.includes('-')) {
      const [start, endRaw] = s.split('-').map((p) => p.trim());
      if (!/^(\d{1,3}\.){3}\d{1,3}$/.test(start)) return 'Range start must be an IPv4 like 10.0.0.1';
      if (!endRaw) return 'Range missing end';
      // End can be a full IP or a single octet (shorthand).
      if (/^\d{1,3}$/.test(endRaw)) {
        const n = Number(endRaw);
        if (n < 0 || n > 255) return 'The last number of a range must be 0 to 255';
        return '';
      }
      if (!/^(\d{1,3}\.){3}\d{1,3}$/.test(endRaw)) return "That isn't an address HOPS can scan (e.g. 192.168.1.5)";
      return '';
    }
    if (!/^(\d{1,3}\.){3}\d{1,3}$/.test(s)) return "That isn't an address HOPS can scan (e.g. 192.168.1.5)";
    return '';
  }

  let draftError = $derived(draft.trim() ? targetError(draft) : '');

  function addDraft() {
    const v = draft.trim();
    if (!v || draftError) return;
    // Normalise: re-emit with a canonical `!` prefix if user typed
    // `NOT 10.x.x.x` so the chip text is consistent.
    const parsed = parseTarget(v);
    const canonical = parsed.exclude ? `!${parsed.body}` : parsed.body;
    if (targets.includes(canonical)) {
      formError = `"${canonical}" is already in the list`;
      return;
    }
    targets = [...targets, canonical];
    draft = '';
    formError = '';
  }

  const includeCount = $derived(targets.filter((t) => !parseTarget(t).exclude).length);

  // ---- effective-host-count math ----------------------------------------
  // Expand each chip to a set of 32-bit IPv4 integers and compute
  // (union of includes) − (union of excludes). Mirrors the backend's
  // expandTargets so the user sees the same count the scan will use.

  function ipToInt(ip: string): number {
    const parts = ip.split('.').map(Number);
    if (parts.length !== 4 || parts.some((p) => isNaN(p) || p < 0 || p > 255)) return NaN;
    // Force unsigned 32-bit so |0 doesn't turn bit 31 negative.
    return (((parts[0] << 24) | (parts[1] << 16) | (parts[2] << 8) | parts[3]) >>> 0);
  }

  function expandChip(chipText: string, out: Set<number>): boolean {
    const { body } = parseTarget(chipText);
    const s = body.trim();
    if (!s) return false;
    if (s.includes('/')) {
      const m = /^((?:\d{1,3}\.){3}\d{1,3})\/(\d{1,2})$/.exec(s);
      if (!m) return false;
      const base = ipToInt(m[1]);
      const prefix = Number(m[2]);
      if (isNaN(base) || prefix < 0 || prefix > 32) return false;
      const hostBits = 32 - prefix;
      if (hostBits > 16) return false; // backend caps at /16; bail out
      const mask = hostBits === 32 ? 0 : (0xffffffff << hostBits) >>> 0;
      const start = (base & mask) >>> 0;
      const count = 2 ** hostBits;
      const includeAll = prefix >= 31;
      const first = includeAll ? 0 : 1;
      const last = includeAll ? count : count - 1;
      for (let i = first; i < last; i++) out.add((start + i) >>> 0);
      return true;
    }
    if (s.includes('-')) {
      const [a, b] = s.split('-').map((p) => p.trim());
      const start = ipToInt(a);
      if (isNaN(start)) return false;
      let end: number;
      if (/^\d{1,3}$/.test(b)) {
        const last = Number(b);
        if (last < 0 || last > 255) return false;
        end = ipToInt(a.replace(/\.\d+$/, `.${last}`));
      } else {
        end = ipToInt(b);
      }
      if (isNaN(end) || end < start) return false;
      for (let i = start; i <= end; i++) out.add(i >>> 0);
      return true;
    }
    const single = ipToInt(s);
    if (isNaN(single)) return false;
    out.add(single);
    return true;
  }

  const rangeSets = $derived.by(() => {
    const includes = new Set<number>();
    const excludes = new Set<number>();
    for (const t of targets) {
      const { exclude } = parseTarget(t);
      expandChip(t, exclude ? excludes : includes);
    }
    return { includes, excludes };
  });

  const effectiveCount = $derived.by(() => {
    let count = 0;
    for (const ip of rangeSets.includes) if (!rangeSets.excludes.has(ip)) count++;
    return count;
  });

  // Task 116: every scan also checks this computer's gateway (usually the router), even outside the
  // range, unless it is Listen only, covers only this computer (127.x), or skips the gateway with !.
  let gateway = $state('');
  let gatewayKind = $state<'router' | 'docker-host'>('router');
  // This computer's gateway couldn't be found out (routes unreadable, or the ask failed): the count
  // may be one short, and says so.
  let gatewayUnknown = $state(false);
  // Why the Addresses box starts empty (Task 161): no home network found here, or its addresses unreadable.
  let cidrProblem = $state('');
  // Said when HOPS has no suggestion and the server gave no reason (the ask failed): one wording.
  const NO_GUESS = "HOPS couldn't guess your home network's addresses. Type them in, e.g. 192.168.1.0/24.";
  const gatewayAdded = $derived.by(() => {
    if (!gateway || intensity === 'passive' || effectiveCount === 0) return false;
    const g = ipToInt(gateway);
    if (isNaN(g) || rangeSets.excludes.has(g)) return false;
    let onlyThisComputer = true;
    for (const ip of rangeSets.includes) {
      if (ip === g && !rangeSets.excludes.has(ip)) return false; // already in the range
      if (!rangeSets.excludes.has(ip) && ip >>> 24 !== 127) onlyThisComputer = false;
    }
    return !onlyThisComputer;
  });
  const scanCount = $derived(effectiveCount + (gatewayAdded ? 1 : 0));

  function removeTarget(t: string) {
    targets = targets.filter((x) => x !== t);
  }

  function handleDraftKeydown(e: KeyboardEvent) {
    if (e.key === 'Enter') {
      e.preventDefault();
      addDraft();
    } else if (e.key === ',') {
      // Convenience: typing a comma also commits the chip.
      e.preventDefault();
      addDraft();
    }
  }

  async function submit(e: Event) {
    e.preventDefault();
    if (submitting) return;
    formError = '';

    // If there's a pending draft, commit it first so users who hit
    // Submit without pressing Enter don't lose their typing.
    if (draft.trim() && !draftError) {
      addDraft();
    }
    if (targets.length === 0) {
      formError = 'Add at least one address to scan.';
      return;
    }
    if (includeCount === 0) {
      formError = 'Everything listed is set to skip. Add at least one address to scan (without !).';
      return;
    }
    if (effectiveCount === 0) {
      formError = 'The addresses to skip cover everything, so nothing would be scanned. Remove one that starts with !.';
      return;
    }
    if (domainError) {
      domainInput?.focus();
      return;
    }
    submitting = true;
    try {
      const scan = await createScan({
        cidr: targets.join(', '),
        intensity,
        label: label.trim(),
        domain: normaliseDomain(domain),
      });
      toast.success('Scan started');
      if (scan.domainNotRemembered) toast.warning(scan.domainNotRemembered);
      goto(`/settings/discovery/${scan.id}`);
    } catch (e) {
      submitting = false;
      if (e instanceof FieldError && e.field === 'domain') {
        // Said under the box; Start stays off until the domain is changed.
        domainError = e.message;
        domainInput?.focus();
        return;
      }
      formError = withLead("Couldn't start the scan", errorReason(e));
    }
  }
</script>

<div class="page">
  <!-- Not in the sidebar: the way back to the Discovery list, at the top. -->
  <BackLink href="/settings/discovery" label="Discovery" />
  <header class="section-header">
    <h2 class="section-title">New discovery scan</h2>
  </header>
  <p class="lede">
    Choose the addresses to scan and how thoroughly. HOPS runs the scan itself, so you can leave this page: the results
    are kept in Discovery.
  </p>

  {#if oldDomain}
    <p class="status-banner boxed tone-info old-domain-note" role="status" data-testid="old-domain-note">
      <Icon icon="mdi:information-outline" width="18" />
      <span>This scan is from an older HOPS. {OLD_DOMAIN_NOTE}</span>
    </p>
  {/if}

  <form onsubmit={submit} class="form">
    <div class="field">
      <label for="target-input">Addresses to scan</label>
      <div class="chips" class:empty={targets.length === 0}>
        {#each targets as t (t)}
          {@const isExclude = t.startsWith('!') || /^not\s/i.test(t)}
          {@const body = parseTarget(t).body}
          <span class="chip" class:chip-exclude={isExclude} title={isExclude ? 'Excluded from the scan' : 'Included in the scan'}>
            {#if isExclude}
              <span class="chip-marker" aria-label="exclude">NOT</span>
            {/if}
            <code>{body}</code>
            <button
              type="button"
              class="chip-remove"
              onclick={() => removeTarget(t)}
              title="Remove"
              aria-label="Remove {t}"
            >
              <Icon icon="mdi:close" width="14" />
            </button>
          </span>
        {/each}
        {#if targets.length === 0}
          <span class="chips-empty">Nothing to scan yet — add addresses below.</span>
        {/if}
      </div>
      <div class="add-row">
        <input
          id="target-input"
          type="text"
          bind:value={draft}
          onkeydown={handleDraftKeydown}
          placeholder="e.g. 192.168.1.0/24"
          autocomplete="off"
          class:invalid={!!draftError}
        />
        <ActionButton action="add" onclick={addDraft} disabled={!draft.trim() || !!draftError} />
      </div>
      <div class="hint">
        A whole network (<code>192.168.1.0/24</code> means every address from 192.168.1.0 to
        192.168.1.255), a range (<code>192.168.1.10-50</code>) or one address
        (<code>192.168.1.5</code>). Press Enter or comma to add.
        Start one with <code>!</code> (or <code>NOT&nbsp;</code>) to skip it — e.g.
        <code>!192.168.1.8-12</code> skips those addresses.
        Up to 65,536 addresses in all.
        {#if draftError}<span class="err">{draftError}</span>{/if}
      </div>
      {#if targets.length === 0 && cidrProblem}
        <div class="count-bad" data-testid="cidr-problem">{cidrProblem}</div>
      {/if}
      {#if targets.length > 0}
        {#if includeCount === 0}
          <div class="count-bad">Everything listed is set to skip. Add at least one address to scan (without !).</div>
        {:else if effectiveCount === 0}
          <div class="count-bad">The addresses to skip cover everything, so nothing would be scanned. Remove one that starts with !.</div>
        {:else}
          <div class="count-good">
            {formatCount(scanCount)} address{scanCount === 1 ? '' : 'es'} will be scanned{#if gatewayAdded}, including
              this computer's gateway, {gateway} ({gatewayKind === 'docker-host' ? 'the computer Docker runs on' : 'usually your router'}),
              which is outside the range{/if}.{#if gatewayUnknown && intensity !== 'passive'}{' '}HOPS couldn't find this computer's gateway, so it may check one more address than this.{/if}
          </div>
        {/if}
      {/if}
    </div>

    <div class="field">
      <label for="label">Label (optional)</label>
      <input
        id="label"
        type="text"
        bind:value={label}
        placeholder="e.g. Main LAN"
        autocomplete="off"
      />
      <div class="hint">Just a note to help you tell scans apart later.</div>
    </div>

    <div class="field">
      <label for="domain">Your domain (optional)</label>
      <input
        id="domain"
        type="text"
        bind:value={domain}
        bind:this={domainInput}
        oninput={() => (domainError = '')}
        placeholder={DOMAIN_PLACEHOLDER}
        autocomplete="off"
        spellcheck="false"
        class:invalid={!!domainError}
        aria-invalid={domainError ? 'true' : undefined}
        aria-describedby="domain-hint"
      />
      <div class="hint" id="domain-hint" data-testid="domain-hint">
        {DOMAIN_HELP}
        {#if domainError}<span class="err" data-testid="domain-error">{domainError}</span>{/if}
        {#if domainMemoryError}<span class="err" data-testid="domain-memory-error">{domainMemoryError}</span>{/if}
      </div>
    </div>

    <div class="field">
      <span class="label">Scan intensity</span>
      <div class="intensity-grid">
        <label class="intensity-card" class:active={intensity === 'passive'}>
          <input type="radio" bind:group={intensity} value="passive" />
          <div class="card-title"><Icon icon="mdi:ear-hearing" width="18" /> Listen only</div>
          <div class="card-body">
            Finds devices that announce themselves on the network; misses
            everything else.
          </div>
        </label>
        <label class="intensity-card" class:active={intensity === 'light'}>
          <input type="radio" bind:group={intensity} value="light" />
          <div class="card-title"><Icon icon="mdi:radar" width="18" /> Light (default)</div>
          <div class="card-body">
            Also knocks on about 65 common ports and looks at any web page
            there. Fast and finds most things.
          </div>
        </label>
        <label class="intensity-card" class:active={intensity === 'full'}>
          <input type="radio" bind:group={intensity} value="full" />
          <div class="card-title"><Icon icon="mdi:radar" width="18" /> Thorough</div>
          <div class="card-body">
            Knocks on about 115 ports and asks each what it is. Slower; finds
            services on unusual ports, and can upset some smart-home devices.
          </div>
        </label>
      </div>
    </div>

    {#if formError}
      <div class="error">{formError}</div>
    {/if}

    <div class="actions">
      <ActionButton action="cancel" onclick={() => goto('/settings/discovery')} />
      <Button type="submit" variant="primary" icon="mdi:radar" disabled={submitting || targets.length === 0 || effectiveCount === 0 || includeCount === 0 || !!domainError}>
        {submitting ? 'Starting…' : `Start scan (${formatCount(scanCount)} address${scanCount === 1 ? '' : 'es'})`}
      </Button>
    </div>
  </form>
</div>

<style>
  /* Width, title and header layout come from the settings shell. */
  .page { color: var(--text-primary); }

  .form { display: flex; flex-direction: column; gap: 1.2rem; }
  .field { display: flex; flex-direction: column; gap: 0.4rem; }
  .field input {
    font-family: var(--font-mono);
  }
  .field input.invalid { border-color: var(--color-error); }
  .hint code {
    background: var(--bg-tertiary);
    padding: 0.05rem 0.3rem;
    border-radius: var(--radius-sm);
    font-size: var(--font-small);
  }
  .err { color: var(--color-error-text); margin-left: 0.5rem; }
  .count-good {
    margin-top: 0.4rem;
    color: var(--color-success-text);
    font-size: var(--font-small);
    font-weight: 500;
  }
  .count-bad {
    margin-top: 0.4rem;
    color: var(--color-error-text);
    font-size: var(--font-small);
    font-weight: 500;
  }

  .chips {
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    padding: 0.5rem;
    min-height: 2.4rem;
    display: flex;
    flex-wrap: wrap;
    gap: 0.35rem;
    align-items: center;
  }
  .chips.empty { padding: 0.6rem 0.7rem; }
  .chips-empty {
    color: var(--text-secondary);
    font-size: var(--font-small);
    font-style: italic;
  }
  .chip-exclude {
    background: color-mix(in srgb, var(--color-error) 12%, transparent) !important;
    border-color: color-mix(in srgb, var(--color-error) 35%, transparent) !important;
  }
  .chip-marker {
    font-size: var(--font-tiny);
    font-weight: 700;
    letter-spacing: 0.04em;
    background: color-mix(in srgb, var(--color-error) 25%, transparent);
    color: var(--color-error-text);
    padding: 0.05rem 0.4rem;
    border-radius: 0.2rem;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    background: var(--bg-tertiary);
    border: 1px solid var(--border);
    border-radius: 999px;
    padding: 0.2rem 0.55rem 0.2rem 0.7rem;
    font-size: var(--font-small);
  }
  .chip code {
    background: transparent;
    font-family: var(--font-mono);
    font-size: var(--font-small);
    padding: 0;
  }
  .chip-remove {
    background: transparent;
    border: none;
    color: var(--text-secondary);
    cursor: pointer;
    display: inline-flex;
    align-items: center;
    border-radius: 50%;
    padding: 0.05rem;
  }
  .chip-remove:hover {
    background: color-mix(in srgb, var(--color-error) 15%, transparent);
    color: var(--color-error);
  }
  .add-row {
    display: flex;
    gap: 0.5rem;
    align-items: stretch;
  }
  .add-row input { flex: 1; }
  .intensity-grid {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(190px, 1fr));
    gap: 0.6rem;
  }
  .intensity-card {
    background: var(--bg-secondary);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    padding: 0.7rem 0.85rem;
    cursor: pointer;
    transition: border-color 0.12s ease, background 0.12s ease;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }
  .intensity-card input[type="radio"] {
    position: absolute;
    opacity: 0;
    pointer-events: none;
  }
  .intensity-card .card-title {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    font-weight: 600;
    font-size: 1rem;
  }
  .intensity-card .card-body {
    color: var(--text-secondary);
    font-size: var(--font-small);
    line-height: 1.35;
  }
  .intensity-card.active {
    border-color: var(--accent, var(--accent));
    background: rgba(79,140,255,0.06);
  }
  .intensity-card:hover { border-color: var(--accent, var(--accent)); }
  .error {
    background: color-mix(in srgb, var(--color-error) 10%, transparent);
    border: 1px solid color-mix(in srgb, var(--color-error) 30%, transparent);
    color: var(--color-error-text);
    border-radius: var(--radius-md);
    padding: 0.6rem 0.8rem;
  }
  .actions { display: flex; gap: 0.6rem; justify-content: flex-end; margin-top: 0.5rem; }
</style>
