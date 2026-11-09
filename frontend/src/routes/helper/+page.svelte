<script lang="ts">
	// "This computer's helper" (/helper): find, download, connect and manage the
	// HOPS helper on the computer this browser runs on. No sign-in: anyone at the
	// computer may connect it (the helper's own Allow step guards that), and the
	// page calls no HOPS API at all: it talks only to the helper on 127.0.0.1,
	// through $lib/helper/client.
	//
	// Every state the client reports reads differently, and every failure shows
	// HOPS's fixed message AND the helper's own reason. findHelper is asked once
	// on load, then only when the person asks (Check again, Connect, after an
	// error that says the connection is gone) or when the page comes back into
	// view while nothing was found: never on a timer, and never while connected
	// (each connected look costs a proof from the helper's shared per-minute budget).
	import { onMount } from 'svelte';
	import {
		BROWSER_PROMPT_HINT,
		HELPER_ERROR_MESSAGES,
		HelperError,
		chooseFolder,
		connect,
		disconnect,
		findHelper,
		listActions,
		openFolder,
		type FindResult,
		type HelperErrorCode,
		type Listing
	} from '$lib/helper/client';
	import {
		detectTarget,
		downloadUrl,
		findTarget,
		HELPER_TARGETS,
		linuxCommand,
		PROCESSOR_HINT,
		targetsFor,
		type Detected,
		type HelperArch
	} from '$lib/helper/download';
	import { copyText } from '$lib/utils/clipboard';

	const version = __APP_VERSION__;

	type Shown = { message: string; reason?: string };
	type Status = { kind: 'checking' } | { kind: 'found'; r: FindResult } | { kind: 'failed'; error: Shown };

	let status = $state<Status>({ kind: 'checking' });
	let prompted = $state(false);
	/** What is being done now (a button's job), shown beside the buttons. */
	let busy = $state<'' | 'connect' | 'choose' | 'open' | 'disconnect' | 'list'>('');
	/** The last action's failure (role=alert) or plain note. */
	let actionError = $state<Shown | null>(null);
	/** A line said before actionError's message (a disconnect the helper wasn't told of). */
	let actionPrefix = $state('');
	let note = $state('');
	let listing = $state<Listing | null>(null);
	let listError = $state<Shown | null>(null);
	let folder = $state('');
	let copyNote = $state('');
	let target = $state<Detected>(detect());
	/** The processor chosen in the download card; until the person picks one, the likely one. */
	let pickedArch = $state<HelperArch | undefined>(undefined);

	let helperState = $derived(status.kind === 'found' ? status.r.state : status.kind);
	let found = $derived(status.kind === 'found' ? status.r : null);
	let hello = $derived(found?.hello);
	let showDownload = $derived(helperState === 'not-found' || helperState === 'helper-outdated');

	function detect(hints: { architecture?: string; bitness?: string } = {}): Detected {
		if (typeof navigator === 'undefined') return { os: undefined, arch: undefined, sure: false };
		const uaData = (navigator as Navigator & { userAgentData?: { platform?: string } }).userAgentData;
		return detectTarget({ userAgent: navigator.userAgent, uaPlatform: uaData?.platform || undefined, ...hints });
	}

	/** Chromium can say the processor (Windows user agents say x64 even on Arm). */
	async function refineTarget() {
		const uaData = (
			navigator as Navigator & {
				userAgentData?: { getHighEntropyValues?: (h: string[]) => Promise<{ architecture?: string; bitness?: string }> };
			}
		).userAgentData;
		if (!uaData?.getHighEntropyValues) return;
		try {
			const v = await uaData.getHighEntropyValues(['architecture', 'bitness']);
			target = detect({ architecture: v.architecture, bitness: v.bitness });
		} catch {
			// The browser wouldn't say: the guess stands, and the page says it is one.
		}
	}

	function shown(e: unknown): Shown {
		if (e instanceof HelperError) return { message: e.message, reason: e.reason };
		return { message: 'Something went wrong in this page.', reason: e instanceof Error ? e.message : String(e) };
	}

	/** Codes that mean the page's picture of the helper is out of date: look once more. */
	const LOOK_AGAIN = new Set<HelperErrorCode>([
		'not-connected',
		'origin-not-allowed',
		'unknown-connection',
		'not-found',
		'wrong-app',
		'blocked',
		'unverified-helper',
		'helper-outdated'
	]);

	/**
	 * mayLookAgain: whether a list failure that says the connection is gone may look once more. A
	 * look that itself came from such a failure may not, so a helper that says "connected" but then
	 * refuses the list can't make the page ask it again and again.
	 */
	async function check(mayLookAgain = true) {
		status = { kind: 'checking' };
		prompted = false;
		listing = null;
		listError = null;
		try {
			const r = await findHelper({ onPrompt: () => (prompted = true) });
			status = { kind: 'found', r };
			if (r.state === 'connected') {
				folder = '';
				await refreshList(mayLookAgain);
			}
		} catch (e) {
			status = { kind: 'failed', error: shown(e) };
		}
	}

	/** Check again: a fresh look, with the last action's failure cleared. */
	function checkAgain() {
		actionError = null;
		actionPrefix = '';
		note = '';
		void check();
	}

	async function refreshList(mayLookAgain = true) {
		busy = 'list';
		listError = null;
		try {
			listing = await listActions();
			folder = listing.folder;
		} catch (e) {
			listing = null;
			listError = shown(e);
			if (mayLookAgain && e instanceof HelperError && LOOK_AGAIN.has(e.code)) {
				actionError = listError;
				listError = null;
				busy = '';
				await check(false);
			}
		} finally {
			if (busy === 'list') busy = '';
		}
	}

	async function act(kind: 'connect' | 'choose' | 'open' | 'disconnect', job: () => Promise<void>) {
		busy = kind;
		actionError = null;
		actionPrefix = '';
		note = '';
		let lookAgain = false;
		try {
			await job();
		} catch (e) {
			if (e instanceof HelperError && e.code === 'cancelled') {
				note = e.message;
			} else {
				actionError = shown(e);
				lookAgain = kind === 'disconnect' || (e instanceof HelperError && LOOK_AGAIN.has(e.code));
			}
		} finally {
			busy = '';
		}
		if (lookAgain) await check();
	}

	function onConnect() {
		void act('connect', async () => {
			await connect();
			await check();
		});
	}

	function onChoose() {
		void act('choose', async () => {
			const r = await chooseFolder();
			folder = r.folder;
			await refreshList();
		});
	}

	function onOpen() {
		void act('open', () => openFolder());
	}

	function onDisconnect() {
		void act('disconnect', async () => {
			try {
				await disconnect();
			} catch (e) {
				// The client says whether the browser did forget (only telling the helper failed).
				if (e instanceof HelperError && e.connectionForgotten === true) {
					actionPrefix = 'This browser has forgotten its connection, but the HOPS helper may still list this HOPS address.';
				}
				throw e;
			}
			await check();
		});
	}

	async function copyCommand(cmd: string) {
		copyNote = '';
		try {
			await copyText(cmd); // the Clipboard API, or (plain http) the textarea copy
			copyNote = 'Copied.';
		} catch {
			copyNote = "Couldn't copy it: select the line and copy it yourself.";
		}
	}

	onMount(() => {
		void refineTarget();
		void check();
		// Installed (or updated) it meanwhile and came back: look again, but only while there is no
		// helper this page can use (never while connected: no polling).
		const onVisible = () => {
			if (
				document.visibilityState === 'visible' &&
				(helperState === 'not-found' || helperState === 'helper-outdated') &&
				!busy
			) {
				void check();
			}
		};
		document.addEventListener('visibilitychange', onVisible);
		return () => document.removeEventListener('visibilitychange', onVisible);
	});

	const HEADINGS: Record<string, string> = {
		checking: 'Looking for the HOPS helper…',
		'not-found': 'Not found on this computer',
		blocked: 'Your browser is blocking HOPS',
		'unsupported-os': 'Not available for macOS yet',
		'unsupported-device': 'Not available on this device',
		'wrong-app': 'Another program is in the way',
		'unverified-helper': "Not trusted: it couldn't prove it's your HOPS helper",
		'helper-outdated': 'The HOPS helper needs updating',
		connected: 'Connected',
		failed: "HOPS can't check for the HOPS helper"
	};
	let heading = $derived(
		helperState === 'found-not-connected' ? `Found: HOPS helper ${hello?.version ?? ''}`.trim() : (HEADINGS[helperState] ?? helperState)
	);
	let stateMessage = $derived(
		status.kind === 'failed'
			? status.error.message
			: helperState === 'checking'
				? 'Looking for the HOPS helper on this computer.'
				: helperState === 'connected'
					? ''
					: helperState === 'helper-outdated'
						? 'This HOPS needs a newer HOPS helper. Download the latest one below and run it: it installs over this one.'
						: HELPER_ERROR_MESSAGES[helperState as HelperErrorCode]
	);
	let detail = $derived(status.kind === 'failed' ? status.error.reason : found?.detail);
	let showHint = $derived((helperState === 'checking' && prompted) || (helperState === 'not-found' && found?.promptPossible === true));
	let canCheckAgain = $derived(
		helperState !== 'checking' && helperState !== 'connected' && helperState !== 'found-not-connected' && helperState !== 'unsupported-os' && helperState !== 'unsupported-device'
	);
	// A processor with no HOPS helper (32-bit x86) preselects nothing: no download until one is picked.
	let chosen = $derived(
		target.os && (pickedArch ?? target.arch) ? findTarget(target.os, (pickedArch ?? target.arch)!) : undefined
	);
</script>

<svelte:head>
	<title>This computer's helper · HOPS</title>
</svelte:head>

<main class="helper-page">
	<section class="card" aria-labelledby="helper-title">
		<h1 id="helper-title">This computer's helper</h1>
		<p>
			The HOPS helper is a small program on this computer. When an SSH script tile is clicked, it runs that script from
			this computer's HOPS actions folder and shows HOPS what the script prints. Each computer has its own HOPS helper
			and its own HOPS actions folder.
		</p>
		<p class="responsibility">
			Whoever writes a script is responsible for its security, functionality, robustness and correctness. HOPS only runs
			scripts and shows what they print.
		</p>
	</section>

	<section class="card" aria-labelledby="helper-state" aria-busy={helperState === 'checking'}>
		<h2 id="helper-state" class="state state-{helperState}">{heading}</h2>
		<div role="status" class="state-text">
			{#if stateMessage}<p>{stateMessage}</p>{/if}
			{#if detail}<p class="reason">{detail}</p>{/if}
			{#if showHint}<p class="hint">{BROWSER_PROMPT_HINT}</p>{/if}
		</div>

		{#if helperState === 'blocked'}
			<p>
				What works instead: in this browser's site settings for this HOPS address, allow local network access, then choose
				Check again. Or open HOPS in another browser on this computer: Chrome, Edge and Firefox can all reach the HOPS
				helper.
			</p>
		{/if}

		{#if helperState === 'found-not-connected'}
			<div class="actions">
				<button type="button" class="btn-primary" disabled={busy !== ''} onclick={onConnect}>Connect</button>
			</div>
			{#if busy === 'connect'}
				<p class="hint" role="status">
					The HOPS helper is asking on this computer: choose Allow in the HOPS helper's window on this computer (it may open
					as a new browser tab, or behind this window).
				</p>
			{/if}
		{/if}

		{#if helperState === 'connected' && hello}
			<dl class="info" data-testid="helper-info">
				<dt>Account</dt>
				<dd>{hello.account ?? 'Not given by the HOPS helper'}</dd>
				<dt>Version</dt>
				<dd>{hello.version}</dd>
				<dt>HOPS actions folder</dt>
				<dd class="path">{folder || 'Not known yet'}</dd>
			</dl>
			<p class="responsibility">Scripts in this folder are yours: HOPS runs them and shows what they print, nothing more.</p>
			<div class="actions">
				<button type="button" class="btn-secondary" disabled={busy !== ''} onclick={onChoose}>Choose folder…</button>
				<button type="button" class="btn-secondary" disabled={busy !== ''} onclick={onOpen}>Open folder</button>
				<button type="button" class="btn-secondary" disabled={busy !== ''} onclick={() => void refreshList()}>Refresh the list</button>
				<button type="button" class="btn-secondary" disabled={busy !== ''} onclick={onDisconnect}>Disconnect</button>
			</div>
			{#if busy === 'choose'}
				<p class="hint" role="status">Choose a folder in the window the HOPS helper opened on this computer.</p>
			{/if}
		{/if}

		{#if actionError}
			<div class="error" role="alert">
				{#if actionPrefix}<p>{actionPrefix}</p>{/if}
				<p>{actionError.message}</p>
				{#if actionError.reason}<p class="reason">{actionError.reason}</p>{/if}
			</div>
		{/if}
		{#if note}<p class="note" role="status">{note}</p>{/if}

		{#if canCheckAgain}
			<div class="actions">
				<button type="button" class="btn-secondary" onclick={checkAgain}>Check again</button>
			</div>
		{/if}
	</section>

	{#if helperState === 'connected'}
		<section class="card" aria-labelledby="actions-title">
			<h2 id="actions-title">Actions</h2>
			{#if listError}
				<div class="error" role="alert">
					<p>{listError.message}</p>
					{#if listError.reason}<p class="reason">{listError.reason}</p>{/if}
				</div>
			{:else if !listing}
				<p class="muted" role="status">Reading the HOPS actions folder…</p>
			{:else if listing.folderError}
				<div class="error" role="alert">
					<p>The HOPS actions folder can't be read, so HOPS can't list its actions.</p>
					<p class="reason">{listing.folderError}</p>
					<p>Put the folder back, or choose another one, then choose Refresh the list.</p>
				</div>
			{:else}
				{#if listing.actions.length === 0}
					<p>No scripts in the HOPS actions folder yet. Put a script in it, then choose Refresh the list.</p>
				{:else}
					<p class="muted">Each script is one action, named after its file. SSH script tiles choose from these.</p>
					<ul class="list" aria-label="Actions">
						{#each listing.actions as a (a.file)}
							<li><span class="name">{a.name}</span> <span class="file">{a.file}</span></li>
						{/each}
					</ul>
				{/if}
				{#if listing.ignored.length > 0}
					<h3>Ignored files</h3>
					<ul class="list" aria-label="Ignored files">
						{#each listing.ignored as f (f.file)}
							<li><span class="file">{f.file}</span>: {f.reason}</li>
						{/each}
					</ul>
				{/if}
			{/if}
		</section>
	{/if}

	{#if showDownload}
		<section class="card" aria-labelledby="download-title">
			<h2 id="download-title">Get the HOPS helper</h2>
			{#if target.os}
				{#if target.unsupported}
					<p class="note" role="note">
						There's no HOPS helper for {target.unsupported} processors{target.sure ? ', and this computer has one.' : ', and this computer probably has one.'}
						If that's wrong, choose this computer's processor below.
					</p>
				{/if}
				<fieldset class="processors">
					<legend>This computer's processor</legend>
					{#each targetsFor(target.os) as t (t.arch)}
						<label class="processor">
							<input type="radio" name="processor" value={t.arch} checked={chosen?.arch === t.arch} onchange={() => (pickedArch = t.arch)} />
							<span>{t.choice}</span>
							{#if t.arch === target.arch}
								<span class="likely">{target.sure ? '(this computer)' : '(probably)'}</span>
							{/if}
						</label>
					{/each}
					{#if !target.sure}<p class="muted hint-line">{PROCESSOR_HINT[target.os]}</p>{/if}
				</fieldset>
				{#if chosen}
				<p>
					<a class="btn-primary download" href={downloadUrl(version, chosen)} download>
						Download the HOPS helper {version} for {chosen.label}
					</a>
				</p>
				<ol class="steps">
					{#if target.os === 'windows'}
						<li>Download the HOPS helper.</li>
						<li>
							Open the downloaded file. Windows may say “Windows protected your PC”, because the HOPS helper isn't signed yet:
							choose More info, then Run anyway.
						</li>
						<li>
							The HOPS helper installs itself for your account (no administrator rights needed) and starts. It starts again
							each time you sign in to Windows.
						</li>
					{:else}
						<li>Download the HOPS helper.</li>
						<li>
							Browsers save downloads without permission to run, so make it runnable and start it: copy this line into a
							terminal.
							<div class="command">
								<code data-testid="linux-command">{linuxCommand(version, chosen)}</code>
								<button type="button" class="btn-secondary" onclick={() => void copyCommand(linuxCommand(version, chosen))}>Copy</button>
							</div>
							{#if copyNote}<p class="note" role="status">{copyNote}</p>{/if}
							<p class="muted">If your browser saved it somewhere other than your Downloads folder, change the path.</p>
						</li>
						<li>
							The HOPS helper installs itself for your account (in ~/.local/bin) and starts. It starts again each time you
							sign in.
						</li>
					{/if}
					<li>Come back to this page and choose Check again, then Connect.</li>
				</ol>
				{/if}
			{:else}
				<p>
					HOPS couldn't tell which system this computer runs. The HOPS helper runs on Windows and Linux: choose the download
					for this computer.
				</p>
				<ul class="list">
					{#each HELPER_TARGETS as t (t.os + t.arch)}
						<li><a href={downloadUrl(version, t)} download>{t.label}</a>: {t.choice}</li>
					{/each}
				</ul>
				<p class="muted">{PROCESSOR_HINT.linux} {PROCESSOR_HINT.windows}</p>
			{/if}
		</section>
	{/if}
</main>

<style>
	.helper-page {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 1rem;
		padding: 2rem 1rem;
	}
	.card {
		width: 100%;
		max-width: 42rem;
		box-sizing: border-box;
		background: var(--bg-secondary);
		color: var(--text-primary);
		border: 1px solid var(--border);
		border-radius: 0.6rem;
		padding: 1.25rem 1.5rem;
	}
	h1 {
		margin: 0 0 0.75rem;
		font-size: 1.35rem;
	}
	h2 {
		margin: 0 0 0.5rem;
		font-size: 1.15rem;
	}
	h3 {
		margin: 1rem 0 0.4rem;
		font-size: 1rem;
	}
	p {
		margin: 0.4rem 0;
		line-height: 1.45;
	}
	.state-connected {
		color: var(--color-success-text);
	}
	.responsibility {
		padding: 0.5rem 0.7rem;
		border-left: 3px solid var(--accent-solid);
		background: var(--bg-primary);
	}
	.reason {
		color: var(--text-secondary);
		font-size: 0.92rem;
		overflow-wrap: anywhere;
	}
	.hint {
		color: var(--color-warning-text);
	}
	.error {
		color: var(--color-error-text);
		margin: 0.6rem 0;
	}
	.error .reason {
		color: var(--color-error-text);
		opacity: 0.85;
	}
	.muted {
		color: var(--text-secondary);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.6rem;
		margin-top: 0.8rem;
	}
	.info {
		display: grid;
		grid-template-columns: max-content 1fr;
		gap: 0.3rem 1rem;
		margin: 0.6rem 0;
	}
	.info dt {
		font-weight: 600;
	}
	.info dd {
		margin: 0;
	}
	.path,
	.file,
	code {
		font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
		overflow-wrap: anywhere;
	}
	.list {
		margin: 0.4rem 0;
		padding-left: 1.2rem;
	}
	.list li {
		margin: 0.2rem 0;
	}
	.name {
		font-weight: 600;
	}
	.file {
		color: var(--text-secondary);
		font-size: 0.9rem;
	}
	.steps {
		padding-left: 1.4rem;
	}
	.steps li {
		margin: 0.45rem 0;
	}
	.command {
		display: flex;
		align-items: center;
		gap: 0.6rem;
		margin: 0.4rem 0;
	}
	.command code {
		flex: 1;
		padding: 0.45rem 0.6rem;
		border: 1px solid var(--border);
		border-radius: 0.35rem;
		background: var(--bg-primary);
		user-select: all;
	}
	.download {
		display: inline-block;
		text-decoration: none;
	}
	.processors {
		border: 1px solid var(--border);
		border-radius: 0.35rem;
		margin: 0.4rem 0 0.8rem;
		padding: 0.5rem 0.8rem;
	}
	.processors legend {
		font-weight: 600;
		padding: 0 0.3rem;
	}
	.processor {
		display: flex;
		align-items: baseline;
		gap: 0.5rem;
		margin: 0.3rem 0;
		cursor: pointer;
	}
	.likely {
		color: var(--text-secondary);
	}
	.hint-line {
		font-size: 0.9rem;
	}
</style>
