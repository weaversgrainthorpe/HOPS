<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { globalAnimationScope, playAppear, playSoftPulse } from '$lib/editor/drag/flourishes';
  import Button from '$lib/components/shared/Button.svelte';
  import { toast } from '$lib/stores/toast';
  import { copyText } from '$lib/utils/clipboard';
  import {
    getHelperComputers,
    getHelperInstallInfo,
    setHelperAddress,
    mintHelperCode,
    renameHelperComputer,
    removeHelperComputer,
    getHelperActions
  } from '$lib/utils/api';
  import {
    PLATFORM_LABEL,
    computerState,
    detectPlatform,
    expired,
    installLine,
    lineOrder,
    needsUpdate,
    platformOf,
    stateText,
    systemText,
    uninstallLine,
    updateLine,
    whereToRun,
    minutesLeft,
    type ActionsView,
    type Computer,
    type InstallInfo,
    type Platform
  } from '$lib/helper/computers';

  // Settings › HOPS helpers: the computers paired with this HOPS (each runs the HOPS helper, which
  // runs the scripts SSH script tiles name), and Add a computer: one line to paste on it. A failed
  // load is an error, never an empty list; a failed save says so where it happened.

  let computers = $state<Computer[] | null>(null);
  let listError = $state<string | null>(null);
  let info = $state<InstallInfo | null>(null);
  let infoError = $state<string | null>(null);
  let loading = $state(false);
  let now = $state(Date.now());

  // Removed on this page: kept in view with the uninstall line until dismissed.
  let removed = $state<Record<string, true>>({});
  let confirming = $state<string | null>(null);
  let removeError = $state<Record<string, string>>({});
  let renameError = $state<Record<string, string>>({});
  let actions = $state<Record<string, { loading: boolean; view?: ActionsView; error?: string }>>({});

  // Add a computer.
  let adding = $state(false);
  let address = $state('');
  let savedAddress = $state('');
  let addressError = $state<string | null>(null);
  let addressSaving = $state(false);
  // The address before this page changed it, while computers were set up: they still use it.
  let movedFrom = $state<string | null>(null);
  // Move lines: a fresh code per computer, for HOPS's saved address.
  let moveCodes = $state<Record<string, { code: string; expiresAt: string }>>({});
  let moveError = $state<Record<string, string>>({});
  let folder = $state('');
  let code = $state<{ code: string; expiresAt: string } | null>(null);
  let codeError = $state<string | null>(null);
  let minting = $state(false);
  let showAll = $state(false);

  const detected = typeof navigator === 'undefined' ? 'other' : detectPlatform(navigator as Navigator & { userAgentData?: { platform?: string } });
  const order = lineOrder(detected);

  let hopsVersion = $derived(info?.hopsVersion ?? '');
  let shownPlatforms = $derived(showAll ? order : order.slice(0, 1));
  let codeExpired = $derived(!!code && expired(code.expiresAt, now));
  let updateExpired = $derived(!!info && expired(info.updateKeyExpiresAt, now));

  const errText = (e: unknown) => (e instanceof Error && e.message ? e.message : 'the request failed');

  // quiet: the page's own refresh (no spinner on the Refresh button). A
  // computer removed here stays in the list, with its uninstall line, until
  // dismissed, though HOPS no longer lists it.
  async function loadComputers(quiet = false) {
    if (!quiet) loading = true;
    try {
      const fresh = await getHelperComputers();
      const kept = (computers ?? []).filter((c) => removed[c.id] && !fresh.some((f) => f.id === c.id));
      computers = [...fresh, ...kept];
      listError = null;
      void showChanges(fresh);
    } catch (e) {
      listError = errText(e);
    } finally {
      if (!quiet) loading = false;
    }
  }

  // What changed since the list was last shown (never on the first load): a computer that came online
  // pulses its dot once, and one that wasn't listed slides in. Decoration only: the list is already shown.
  let lastOnline: Map<string, boolean> | null = null;
  let listEl = $state<HTMLElement | null>(null);
  async function showChanges(fresh: Computer[]) {
    const before = lastOnline;
    lastOnline = new Map(fresh.map((c) => [c.id, c.online === true]));
    if (!before) return;
    const cameOnline = fresh.filter((c) => c.online === true && before.get(c.id) === false).map((c) => c.id);
    const appeared = fresh.filter((c) => !before.has(c.id)).map((c) => c.id);
    if (cameOnline.length === 0 && appeared.length === 0) return;
    await tick();
    const rowOf = (id: string) =>
      Array.from(listEl?.querySelectorAll<HTMLElement>('[data-computer-id]') ?? []).find((el) => el.dataset.computerId === id) ?? null;
    const scope = globalAnimationScope();
    for (const id of cameOnline) playSoftPulse(scope, rowOf(id)?.querySelector<HTMLElement>('.dot') ?? null);
    for (const id of appeared) playAppear(scope, rowOf(id));
  }

  // Computers come online, go offline and appear (a line was just run) by
  // themselves: the list refreshes every few seconds while the page is seen.
  const REFRESH_MS = 5_000;
  let refreshing = false;
  async function autoRefresh() {
    if (refreshing || loading || (typeof document !== 'undefined' && document.visibilityState === 'hidden')) return;
    refreshing = true;
    try {
      await loadComputers(true);
    } finally {
      refreshing = false;
    }
  }

  async function loadInfo() {
    try {
      const i = await getHelperInstallInfo();
      info = i;
      infoError = null;
      savedAddress = i.helperAddress;
      // Prefilled with this browser's address of HOPS until one is saved.
      if (address === '') address = i.helperAddress || (typeof location === 'undefined' ? '' : location.origin);
    } catch (e) {
      infoError = errText(e);
    }
  }

  onMount(() => {
    void loadComputers();
    void loadInfo();
    const id = setInterval(() => (now = Date.now()), 15_000);
    const poll = setInterval(() => void autoRefresh(), REFRESH_MS);
    const onVisible = () => {
      if (document.visibilityState === 'visible') {
        now = Date.now();
        void autoRefresh();
      }
    };
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      clearInterval(id);
      clearInterval(poll);
      document.removeEventListener('visibilitychange', onVisible);
    };
  });

  async function saveAddress(): Promise<boolean> {
    addressSaving = true;
    try {
      const before = savedAddress;
      const saved = await setHelperAddress(address);
      if (before && saved !== before && (computers?.length ?? 0) > 0) movedFrom = movedFrom ?? before;
      if (saved === movedFrom) movedFrom = null;
      savedAddress = saved;
      moveCodes = {};
      address = saved;
      addressError = null;
      if (info) info = { ...info, helperAddress: saved };
      return true;
    } catch (e) {
      addressError = errText(e);
      return false;
    } finally {
      addressSaving = false;
    }
  }

  async function newLine() {
    adding = true;
    codeError = null;
    // The scripts are made with HOPS's saved address: save the one shown first.
    if (address.trim() === '') {
      addressError = 'Enter the HOPS address for helpers first.';
      return;
    }
    if (address !== savedAddress && !(await saveAddress())) return;
    minting = true;
    try {
      code = await mintHelperCode();
      now = Date.now();
    } catch (e) {
      code = null;
      codeError = errText(e);
    } finally {
      minting = false;
    }
  }

  async function moveLine(c: Computer) {
    const { [c.id]: _, ...rest } = moveError;
    moveError = rest;
    try {
      if (address !== savedAddress && !(await saveAddress())) throw new Error(addressError ?? "the address couldn't be saved");
      moveCodes = { ...moveCodes, [c.id]: await mintHelperCode() };
      now = Date.now();
    } catch (e) {
      moveError = { ...moveError, [c.id]: errText(e) };
    }
  }

  async function copy(text: string, what: string) {
    try {
      await copyText(text);
      toast.success(`Copied the ${what}`);
    } catch (e) {
      toast.error(`Couldn't copy the ${what}: ${errText(e)}. Select it and copy it instead.`);
    }
  }

  async function rename(c: Computer, value: string) {
    const name = value.trim();
    if (name === c.name) return;
    try {
      const next = await renameHelperComputer(c.id, name);
      computers = (computers ?? []).map((x) => (x.id === c.id ? { ...next, online: next.online } : x));
      const { [c.id]: _, ...rest } = renameError;
      renameError = rest;
      toast.success(`Renamed to '${next.name}'`);
    } catch (e) {
      renameError = { ...renameError, [c.id]: errText(e) };
    }
  }

  async function remove(c: Computer) {
    try {
      await removeHelperComputer(c.id);
      removed = { ...removed, [c.id]: true };
      confirming = null;
      const { [c.id]: _, ...rest } = removeError;
      removeError = rest;
    } catch (e) {
      removeError = { ...removeError, [c.id]: errText(e) };
    }
  }

  function dismiss(c: Computer) {
    computers = (computers ?? []).filter((x) => x.id !== c.id);
    const { [c.id]: _, ...rest } = removed;
    removed = rest;
  }

  async function showActions(c: Computer) {
    actions = { ...actions, [c.id]: { loading: true } };
    try {
      const view = await getHelperActions(c.id);
      actions = { ...actions, [c.id]: { loading: false, view } };
    } catch (e) {
      actions = { ...actions, [c.id]: { loading: false, error: errText(e) } };
    }
  }

  const when = (iso: string) => {
    const t = Date.parse(iso);
    return Number.isNaN(t) ? iso : new Date(t).toLocaleString();
  };
</script>

<header class="section-header">
  <h2 class="section-title">HOPS helpers</h2>
</header>
<p class="lede">
  The HOPS helper runs on a computer you want SSH script tiles to run scripts on. It runs only the scripts in its HOPS actions
  folder on that computer, and only when a tile names one. Nothing on that computer listens on the network: the helper
  connects to HOPS.
</p>

{#if info && !info.downloads.available}
  <div class="alert-error" role="alert">
    Lines from this HOPS won't work: {info.downloads.problem ?? 'this HOPS has no HOPS helper downloads.'}
  </div>
{/if}
{#if infoError}
  <div class="alert-error" role="alert">Couldn't load the HOPS helper downloads and address: {infoError}</div>
{/if}

<section aria-labelledby="computers-heading">
  <div class="row-head">
    <h3 id="computers-heading">Computers</h3>
    <Button variant="secondary" size="small" icon="mdi:refresh" onclick={() => void loadComputers()} loading={loading}>Refresh</Button>
  </div>

  {#if listError}
    <div class="alert-error" role="alert">
      Couldn't load the computers: {listError}
      {#if computers}<br />The list below may be out of date.{/if}
    </div>
  {/if}

  {#if movedFrom && savedAddress}
    <p class="notice moved" role="status">
      HOPS's address for helpers is now {savedAddress}. Computers already set up still use {movedFrom}. If HOPS isn't
      reachable there any more, run each computer's Move line (under "Update, move or uninstall lines"): it keeps the
      computer and its tiles.
    </p>
  {/if}

  {#if computers === null}
    {#if !listError}<p class="muted">Loading…</p>{/if}
  {:else if computers.length === 0}
    <p class="muted">No computers yet. Add one below.</p>
  {:else}
    <ul class="computers" class:stale={!!listError} bind:this={listEl}>
      {#each computers as c (c.id)}
        {@const state = computerState(c, hopsVersion, !!removed[c.id])}
        {@const platform = platformOf(c)}
        <li class="computer" data-state={state} data-computer-id={c.id} aria-label={c.name}>
          <div class="computer-head">
            <span class="dot dot-{state}" aria-hidden="true"></span>
            {#if state === 'removed'}
              <strong class="name-text">{c.name}</strong>
            {:else}
              <input
                class="name"
                value={c.name}
                maxlength="64"
                aria-label="Name of {c.name}"
                onchange={(e) => void rename(c, (e.currentTarget as HTMLInputElement).value)}
              />
            {/if}
            <span class="state state-{state}" title={c.lastSeen ? `Last seen ${when(c.lastSeen)}` : undefined}>{stateText(c, state, hopsVersion, now)}</span>
          </div>
          {#if renameError[c.id]}<p class="field-error" role="alert">Couldn't rename it: {renameError[c.id]}</p>{/if}

          {#if state === 'removed'}
            {#if platform}
              <p class="hint">To take the HOPS helper off that computer (its HOPS actions folder is kept): {whereToRun(platform, true)}</p>
              <div class="line-row">
                <code class="line">{uninstallLine(platform)}</code>
                <Button variant="secondary" size="small" icon="mdi:content-copy" onclick={() => void copy(uninstallLine(platform), 'uninstall line')}>Copy</Button>
              </div>
            {/if}
            <Button variant="ghost" size="small" onclick={() => dismiss(c)}>Dismiss</Button>
          {:else}
            <dl class="facts">
              <div><dt>System</dt><dd>{systemText(c)}</dd></div>
              <div>
                <dt>Helper version</dt>
                <dd>
                  {c.version || 'not known yet'}
                  {#if needsUpdate(c, hopsVersion)}<span class="badge-update">Update</span>{/if}
                </dd>
              </div>
              <div><dt>Runs scripts as</dt><dd>{c.account || 'not known yet'}</dd></div>
              <div><dt>HOPS actions folder</dt><dd class="path">{c.folder || 'not known yet'}</dd></div>
            </dl>

            <div class="actions-block">
              <Button variant="secondary" size="small" icon="mdi:script-text-outline" loading={actions[c.id]?.loading} onclick={() => void showActions(c)}>
                {actions[c.id]?.view || actions[c.id]?.error ? 'Show its actions again' : 'Show its actions'}
              </Button>
              {#if actions[c.id]?.error}
                <p class="field-error" role="alert">Couldn't get its actions: {actions[c.id]?.error}</p>
              {:else if actions[c.id]?.view}
                {@const v = actions[c.id]!.view!}
                {#if v.stale}
                  <p class="notice">{v.problem}{#if v.at} (from {when(v.at)}){/if}</p>
                {/if}
                {#if v.listing}
                  {#if v.listing.folderError}<p class="field-error">{v.listing.folderError}</p>{/if}
                  {#if v.listing.actions.length}
                    <ul class="action-list" aria-label="Actions on {c.name}">
                      {#each v.listing.actions as a (a.file)}
                        <li><strong>{a.name}</strong> <span class="muted">{a.file}</span></li>
                      {/each}
                    </ul>
                  {:else if !v.listing.folderError}
                    <p class="muted">No actions in its folder yet.</p>
                  {/if}
                  {#if v.listing.ignored.length}
                    <p class="muted">Not used as actions:</p>
                    <ul class="action-list" aria-label="Files not used on {c.name}">
                      {#each v.listing.ignored as f (f.file)}
                        <li><span class="path">{f.file}</span>: {f.reason}</li>
                      {/each}
                    </ul>
                  {/if}
                {/if}
              {/if}
            </div>

            {#if platform}
              <details class="lines" open={needsUpdate(c, hopsVersion) || !!movedFrom}>
                <summary>Update, move or uninstall lines</summary>
                {#if info}
                  <p class="hint">
                    Update the HOPS helper to this HOPS's version (it keeps its pairing and folder). {whereToRun(platform)}
                  </p>
                  <div class="line-row" class:expired={updateExpired}>
                    <code class="line" data-line="update">{updateLine(platform, savedAddress, info.updateKey)}</code>
                    <Button variant="secondary" size="small" icon="mdi:content-copy" disabled={updateExpired || !savedAddress} onclick={() => void copy(updateLine(platform, savedAddress, info!.updateKey), 'update line')}>Copy</Button>
                  </div>
                  {#if updateExpired}
                    <p class="field-error">This update line is over an hour old. <button class="link" onclick={() => void loadInfo()}>Get a new one</button></p>
                  {:else}
                    <p class="muted small">This update line works for 1 hour.</p>
                  {/if}
                {/if}
                <p class="hint">
                  Move it to HOPS at {savedAddress || 'the address below'}, when HOPS has a new address (it keeps the computer and its tiles). {whereToRun(platform)}
                </p>
                {#if moveCodes[c.id]}
                  {@const mc = moveCodes[c.id]}
                  {@const mExpired = expired(mc.expiresAt, now)}
                  <div class="line-row" class:expired={mExpired}>
                    <code class="line" data-line="move">{installLine(platform, savedAddress, mc.code)}</code>
                    <Button variant="secondary" size="small" icon="mdi:content-copy" disabled={mExpired} onclick={() => void copy(installLine(platform, savedAddress, mc.code), 'move line')}>Copy</Button>
                  </div>
                  <p class={mExpired ? 'field-error' : 'muted small'}>
                    {mExpired ? 'This Move line has expired: lines work once, for 1 hour.' : `This Move line works once, for 1 hour (${minutesLeft(mc.expiresAt, now)}).`}
                  </p>
                {/if}
                <Button variant="secondary" size="small" icon="mdi:swap-horizontal" onclick={() => void moveLine(c)}>{moveCodes[c.id] ? 'New Move line' : 'Get a Move line'}</Button>
                {#if moveError[c.id]}<p class="field-error" role="alert">Couldn't get a Move line: {moveError[c.id]}</p>{/if}
                <p class="hint">Uninstall it (its HOPS actions folder is kept). {whereToRun(platform, true)}</p>
                <div class="line-row">
                  <code class="line">{uninstallLine(platform)}</code>
                  <Button variant="secondary" size="small" icon="mdi:content-copy" onclick={() => void copy(uninstallLine(platform), 'uninstall line')}>Copy</Button>
                </div>
              </details>
            {/if}

            {#if confirming === c.id}
              <div class="confirm" role="group" aria-label="Remove {c.name}?">
                <p>
                  Remove '{c.name}' from HOPS? Its helper can no longer reach HOPS, and tiles that run its scripts stop working.
                  {#if platform}Then take the HOPS helper off that computer: {whereToRun(platform, true)}{/if}
                </p>
                {#if platform}
                  <div class="line-row">
                    <code class="line">{uninstallLine(platform)}</code>
                    <Button variant="secondary" size="small" icon="mdi:content-copy" onclick={() => void copy(uninstallLine(platform), 'uninstall line')}>Copy</Button>
                  </div>
                {/if}
                {#if removeError[c.id]}<p class="field-error" role="alert">Couldn't remove it: {removeError[c.id]}</p>{/if}
                <div class="buttons">
                  <Button variant="danger" size="small" onclick={() => void remove(c)}>Remove '{c.name}'</Button>
                  <Button variant="secondary" size="small" onclick={() => (confirming = null)}>Cancel</Button>
                </div>
              </div>
            {:else}
              <Button variant="ghost" size="small" icon="mdi:delete-outline" onclick={() => (confirming = c.id)}>Remove</Button>
            {/if}
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

<section aria-labelledby="add-heading" class="add">
  <h3 id="add-heading">Add a computer</h3>
  <p class="hint">
    You get one line to paste on the computer. It downloads the HOPS helper from this HOPS, sets it up to start when the
    computer starts, and links it to HOPS. Scripts run as the account that runs the line; on Windows, that account
    must be an administrator on that computer.
  </p>

  <label class="field">
    <span>HOPS address for helpers</span>
    <input
      type="url"
      bind:value={address}
      placeholder="http://hops.example.lan:8080"
      onchange={() => void saveAddress()}
      aria-describedby="address-hint"
    />
  </label>
  <p class="muted small" id="address-hint">
    Helpers connect to HOPS at this address. Use HOPS's own address, not one through a sign-in proxy.
    {#if address && address === savedAddress}Saved.{:else if addressSaving}Saving…{:else if address !== savedAddress}Not saved yet{#if savedAddress}: the lines use the saved one, {savedAddress}, until you leave the field{/if}.{/if}
  </p>
  {#if addressError}<p class="field-error" role="alert">{addressError}</p>{/if}

  <label class="field">
    <span>Actions folder on that computer (optional)</span>
    <input bind:value={folder} placeholder="Leave empty for ~/HOPS actions, or Documents\HOPS actions on Windows" />
  </label>

  {#if !code}
    <Button variant="primary" icon="mdi:plus" onclick={() => void newLine()} loading={minting}>Add a computer</Button>
  {/if}
  {#if codeError}<p class="field-error" role="alert">Couldn't get a line: {codeError}</p>{/if}

  {#if code}
    <div class="lines-panel" class:expired={codeExpired}>
      {#each shownPlatforms as p (p)}
        <div class="platform-line">
          <h4>{PLATFORM_LABEL[p]}</h4>
          <p class="hint">{whereToRun(p)}</p>
          <div class="line-row">
            <code class="line" data-platform={p}>{installLine(p, savedAddress, code.code, folder)}</code>
            <Button variant="secondary" size="small" icon="mdi:content-copy" disabled={codeExpired} onclick={() => void copy(installLine(p, savedAddress, code!.code, folder), `${PLATFORM_LABEL[p]} line`)}>Copy</Button>
          </div>
        </div>
      {/each}
      {#if !showAll}
        <Button variant="ghost" size="small" onclick={() => (showAll = true)}>Show all</Button>
      {/if}
      {#if codeExpired}
        <p class="field-error" role="status">This line has expired: lines work once, for 1 hour. Get a new line.</p>
      {:else}
        <p class="muted small">This line works once, for 1 hour ({minutesLeft(code.expiresAt, now)}).</p>
      {/if}
      <Button variant="secondary" size="small" icon="mdi:refresh" onclick={() => void newLine()} loading={minting}>New line</Button>
    </div>
  {/if}
</section>

<style>
  .lede,
  .hint {
    color: var(--text-secondary);
  }
  .hint {
    font-size: 0.9rem;
    margin: 0.5rem 0 0.35rem;
  }
  .small {
    font-size: 0.85rem;
  }
  .muted {
    color: var(--text-secondary);
  }
  .stale {
    opacity: 0.6;
  }
  section {
    margin-top: 1.5rem;
  }
  h3 {
    margin: 0;
    font-size: 1.1rem;
  }
  h4 {
    margin: 0.75rem 0 0;
    font-size: 0.95rem;
  }
  .row-head {
    display: flex;
    align-items: center;
    gap: 1rem;
    margin-bottom: 0.75rem;
  }
  .computers {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.75rem;
  }
  .computer {
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    padding: 0.75rem 1rem;
  }
  .computer-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem 0.75rem;
  }
  .name {
    font: inherit;
    font-weight: 600;
    padding: 0.25rem 0.5rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-primary);
    color: var(--text-primary);
    min-width: 0;
    max-width: 100%;
  }
  .dot {
    width: 0.7rem;
    height: 0.7rem;
    border-radius: 50%;
    flex: none;
    background: var(--text-secondary);
  }
  .dot-online {
    background: var(--color-success, #2e7d32);
  }
  .dot-outdated {
    background: var(--color-warning, #b26a00);
  }
  .dot-removed {
    background: var(--color-error, #c62828);
  }
  .state {
    font-size: 0.9rem;
    color: var(--text-secondary);
  }
  .state-outdated {
    color: var(--color-warning-text);
  }
  .facts {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(12rem, 1fr));
    gap: 0.35rem 1rem;
    margin: 0.75rem 0;
  }
  .facts div {
    min-width: 0;
  }
  .facts dt {
    font-size: 0.8rem;
    color: var(--text-secondary);
  }
  .facts dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .path {
    font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, 'Liberation Mono', monospace;
    font-size: 0.85rem;
    overflow-wrap: anywhere;
  }
  .badge-update {
    margin-left: 0.4rem;
    padding: 0.05rem 0.4rem;
    border-radius: var(--radius-md);
    font-size: 0.75rem;
    font-weight: 600;
    color: var(--color-warning-text);
    border: 1px solid currentColor;
  }
  .actions-block {
    margin-bottom: 0.5rem;
  }
  .action-list {
    margin: 0.35rem 0;
    padding-left: 1.25rem;
    font-size: 0.9rem;
  }
  .moved {
    margin: 0 0 0.75rem;
  }
  .notice {
    font-size: 0.9rem;
    color: var(--color-warning-text);
  }
  .lines {
    margin: 0.5rem 0;
  }
  .lines summary {
    cursor: pointer;
    font-size: 0.9rem;
  }
  .line-row {
    display: flex;
    align-items: flex-start;
    gap: 0.5rem;
    min-width: 0;
  }
  .line {
    flex: 1;
    min-width: 0;
    display: block;
    padding: 0.4rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-primary);
    font-size: 0.8rem;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
    user-select: all;
  }
  .expired .line {
    opacity: 0.5;
    text-decoration: line-through;
  }
  .confirm {
    margin-top: 0.5rem;
    padding: 0.75rem;
    border: 1px solid var(--color-error-text);
    border-radius: var(--radius-md);
  }
  .confirm p {
    margin: 0 0 0.5rem;
  }
  .buttons {
    display: flex;
    flex-wrap: wrap;
    gap: 0.5rem;
    margin-top: 0.5rem;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    margin-top: 0.75rem;
    font-size: 0.85rem;
    color: var(--text-secondary);
    max-width: 40rem;
  }
  .field input {
    padding: 0.4rem 0.6rem;
    border: 1px solid var(--border);
    border-radius: var(--radius-md);
    background: var(--bg-secondary);
    color: var(--text-primary);
    font: inherit;
    font-size: 0.9rem;
  }
  .field-error {
    color: var(--color-error-text);
    font-size: 0.9rem;
    margin: 0.35rem 0;
  }
  .lines-panel {
    margin-top: 1rem;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 0.35rem;
  }
  .lines-panel .platform-line {
    width: 100%;
  }
  .link {
    background: none;
    border: none;
    padding: 0;
    color: inherit;
    text-decoration: underline;
    cursor: pointer;
    font: inherit;
  }
  .add :global(button) {
    margin-top: 0.5rem;
  }
</style>
