/**
 * Restart HOPS from Settings › Global settings: after the server has answered the restart request
 * (with its boot id), wait for /api/health to answer with a different boot id: the new HOPS. Never
 * says "restarted" without seeing it; never waits for ever without an answer: the wait ends when HOPS
 * hasn't answered for the whole timeout. While the new start says it is updating (an upgrade, or a
 * restore of an older backup, before it serves), HOPS is answering, so the wait goes on.
 */
export type RestartOutcome = { ok: true } | { ok: false; reason: 'timeout' | 'unsafe' };
import { errorReasonInline } from '#lib/utils/errors.ts';
import { formatDuration } from '#lib/utils/dateTime.ts';
import { OPEN_AS_ADMIN } from '#lib/helper/computers.ts';

export interface WaitOptions {
	/** How long to wait in all (default 60 s). */
	timeoutMs?: number;
	/** Between tries (default 1 s). */
	intervalMs?: number;
	fetchImpl?: typeof fetch;
	sleep?: (ms: number) => Promise<void>;
	now?: () => number;
	/** Stop early (HOPS answered at its new address first). */
	stopped?: () => boolean;
	/**
	 * Each time HOPS answers that it is updating: for how long, in seconds on HOPS's clock (null when its answer
	 * doesn't say). The page shows updatingText of it where it says it is waiting, so the wait never looks frozen.
	 */
	onUpdating?: (seconds: number | null) => void;
}

/** Wait until HOPS answers again as a new start (a boot id other than `oldBootId`). */
export async function waitForRestart(oldBootId: string, opts: WaitOptions = {}): Promise<RestartOutcome> {
	const timeout = opts.timeoutMs ?? 60_000;
	const interval = opts.intervalMs ?? 1_000;
	const doFetch = opts.fetchImpl ?? fetch;
	const sleep = opts.sleep ?? ((ms: number) => new Promise<void>((r) => setTimeout(r, ms)));
	const now = opts.now ?? (() => Date.now());
	let until = now() + timeout;
	while (now() < until && !opts.stopped?.()) {
		await sleep(interval);
		try {
			const res = await doFetch('/api/health', { cache: 'no-store', credentials: 'same-origin' });
			if (res.ok) {
				const body = (await res.json()) as { bootId?: string };
				if (body.bootId && body.bootId !== oldBootId) return { ok: true };
			} else if (res.status === 503) {
				const { state, seconds } = await startState(res);
				// HOPS started again but refused to run on its data: its "can't start safely" page says why.
				if (state === 'refused') return { ok: false, reason: 'unsafe' };
				// The new start is updating before it serves: the timeout counts again from this answer, and the
				// page says for how long it has been updating.
				if (state === 'updating') {
					until = now() + timeout;
					opts.onUpdating?.(seconds);
				}
			}
		} catch {
			// nsf: allow HOPS not answering yet is what a restart looks like, so it tries again.
		}
	}
	return { ok: false, reason: 'timeout' };
}

/**
 * What a 503 from /api/health is: HOPS's own "can't start safely" page ('refused'), its "HOPS is updating"
 * page ('updating', with how many seconds it has been updating), or neither (a reverse proxy's 503 while HOPS is
 * down: the wait goes on).
 */
async function startState(res: Response): Promise<{ state: 'refused' | 'updating' | 'other'; seconds: number | null }> {
	try {
		const body = (await res.json()) as { status?: unknown; seconds?: unknown };
		if (body.status === 'unavailable' || body.status === 'unsafe-to-start') return { state: 'refused', seconds: null };
		if (body.status !== 'updating') return { state: 'other', seconds: null };
		const s = body.seconds;
		return { state: 'updating', seconds: typeof s === 'number' && Number.isFinite(s) && s >= 0 ? s : null };
	} catch {
		return { state: 'other', seconds: null }; // not HOPS's answer: a proxy's page while HOPS restarts, so the wait goes on
	}
}

/**
 * When the "HOPS is updating" page starts to say where to look, and what it says. Twin of the server's
 * safemode updatingLong and updatingLongText (backend/internal/safemode/updating.go); shared cases:
 * backend/internal/safemode/testdata/updating_words.json.
 */
export const UPDATING_LONG_SECONDS = 600;
export const UPDATING_LONG_TEXT = 'This is taking longer than usual. If you run this HOPS, its log says what it is doing.';

/**
 * What a page waiting for a restart says while HOPS answers that it is updating (an upgrade, or a restore of an
 * older backup, before it serves): "HOPS is updating (3 minutes so far).", in the shared duration words, and past
 * 10 minutes the updating page's own "taking longer" line. Without a time from HOPS, only that it is updating.
 */
export function updatingText(seconds: number | null): string {
	if (seconds === null) return 'HOPS is updating.';
	const text = `HOPS is updating (${formatDuration(seconds * 1000)} so far).`;
	return seconds >= UPDATING_LONG_SECONDS ? `${text} ${UPDATING_LONG_TEXT}` : text;
}

/** What a page says when HOPS restarted but its start refused to run on its data. */
export const START_REFUSED_TEXT = "HOPS restarted but couldn't start safely. Reload this page to see what happened and what to do.";

/** How long one picture may take before it counts as "no answer" (a firewall that drops packets would otherwise hold it for minutes). */
export const LOAD_TIMEOUT_MS = 3_000;

/** A picture that loaded, by its size (what the page can know of a picture from another port). */
export interface ProbeSeen {
	width: number;
	height: number;
}

/**
 * How wide the restart probe is while the new start is still updating (an upgrade, or a restore of an older backup,
 * before it serves): it is then one pixel taller than the seconds it has been updating, on HOPS's clock. Once HOPS is
 * ready it is 1 pixel wide. Twin of the server's safemode.UpdatingProbeWidth; shared cases:
 * backend/internal/safemode/testdata/updating_words.json.
 */
export const UPDATING_PROBE_WIDTH = 2;

/**
 * How wide the restart probe is when the new start couldn't start safely and serves its can't-start page instead (a
 * restore waiting at the restart that fails, say): HOPS answers there, but not normally (review 3.6e F4). Twin of the
 * server's safemode.CantStartProbeWidth; shared cases: backend/internal/safemode/testdata/updating_words.json.
 */
export const CANT_START_PROBE_WIDTH = 3;

/** What a page says when HOPS restarted at its new address but couldn't start safely there (said with the link). */
export const START_REFUSED_AT_NEW_TOAST = "HOPS restarted at its new address but couldn't start safely: see Restart HOPS.";

/** Load one picture; its size when it loaded (a server answered with it) within LOAD_TIMEOUT_MS, else null. */
function loadImage(url: string): Promise<ProbeSeen | null> {
	return new Promise((resolve) => {
		const img = new Image();
		let timer: ReturnType<typeof setTimeout> | undefined;
		const done = (ok: boolean) => {
			clearTimeout(timer);
			img.onload = img.onerror = null;
			if (!ok) img.src = ''; // stop a load still hanging
			resolve(ok ? { width: img.naturalWidth, height: img.naturalHeight } : null);
		};
		img.onload = () => done(true);
		img.onerror = () => done(false);
		timer = setTimeout(() => done(false), LOAD_TIMEOUT_MS);
		img.src = url;
	});
}

export interface ProbeOptions {
	timeoutMs?: number;
	intervalMs?: number;
	load?: (url: string) => Promise<ProbeSeen | null>;
	sleep?: (ms: number) => Promise<void>;
	now?: () => number;
	/** Stop early (the other address answered first). */
	stopped?: () => boolean;
	/** Each time the new start answers there that it is still updating: for how long, in seconds on HOPS's clock. */
	onUpdating?: (seconds: number) => void;
}

/**
 * Wait until a NEW start of HOPS answers at another address (a new port). The page can't read another
 * origin's API (the content security policy allows it to connect only to its own address), but it may
 * show pictures from its own host at another port (csp.go: img-src, the one source besides HOPS's own
 * pictures, Task 166): /api/restart-probe.png?not=<the boot id before the restart> is a picture
 * only HOPS serves, and only once it has started again. Another program on that port, or the old HOPS,
 * gives no picture. False when none loaded (or the wait was stopped): never "answers" without seeing it.
 * While the new start is still updating there, its probe says so (UPDATING_PROBE_WIDTH wide): HOPS is answering, so
 * the wait goes on, counted again from that answer, and onUpdating says for how long (never "hasn't heard from it").
 * 'refused' when the new start couldn't start safely and its can't-start page answers (CANT_START_PROBE_WIDTH wide).
 */
export async function waitForAddress(origin: string, oldBootId: string, opts: ProbeOptions = {}): Promise<boolean | 'refused'> {
	const timeout = opts.timeoutMs ?? 60_000;
	const interval = opts.intervalMs ?? 1_000;
	const load = opts.load ?? loadImage;
	const sleep = opts.sleep ?? ((ms: number) => new Promise<void>((r) => setTimeout(r, ms)));
	const now = opts.now ?? (() => Date.now());
	let until = now() + timeout;
	while (now() < until && !opts.stopped?.()) {
		await sleep(interval);
		if (opts.stopped?.()) return false;
		const seen = await load(`${origin}/api/restart-probe.png?not=${encodeURIComponent(oldBootId)}&t=${now()}`);
		if (!seen) continue;
		if (seen.width === CANT_START_PROBE_WIDTH) return 'refused';
		if (seen.width !== UPDATING_PROBE_WIDTH) return true;
		until = now() + timeout;
		opts.onUpdating?.(Math.max(seen.height - 1, 0));
	}
	return false;
}

/** The address HOPS will answer on after the restart, when the saved port differs from the one in use. */
export function addressAfterRestart(loc: { protocol: string; hostname: string }, port: number): string {
	return `${originAt(loc, port)}/settings/global`;
}

/** This page's scheme and host with another port: "http://hops.example.lan:9090". */
export function originAt(loc: { protocol: string; hostname: string }, port: number): string {
	const host = loc.hostname.includes(':') ? `[${loc.hostname}]` : loc.hostname;
	return `${loc.protocol}//${host}:${port}`;
}

/** How this HOPS runs, as the server says (GET /api/settings and /api/backups, "runtime"). */
export interface RestartRuntime {
	/** In a Docker/Podman container. */
	container?: boolean;
	/** The server's operating system, as Go names it ("linux", "windows", "darwin"). */
	os?: string;
	/** The systemd service HOPS runs as ("hops-test"); absent when it isn't one or the name can't be read. */
	systemdUnit?: string;
	/** systemdUnit is a per-user service (systemctl --user, no sudo). */
	systemdUser?: boolean;
}

/** Said when HOPS refused or didn't answer the restart request: nothing changed. */
export function restartRefusedText(e: unknown): string {
	return `HOPS didn't restart: ${errorReasonInline(e)}. Nothing changed.`;
}

/** Said when HOPS hasn't answered as a new start within the wait. */
export const NOT_ANSWERED_TEXT =
	"HOPS hasn't answered for a minute. It may still be starting, or it couldn't start itself again: restart it the way you installed it (Other ways to restart HOPS, below), then reload this page.";

export type RequestOutcome = { ok: true; bootId: string } | { ok: false; reason: 'refused'; text: string };

/** Ask HOPS to restart: its answer carries the boot id the restart changes; a refusal says nothing changed. */
export async function requestRestart(request: () => Promise<{ bootId: string }>): Promise<RequestOutcome> {
	let bootId: string;
	try {
		bootId = (await request()).bootId;
	} catch (e) {
		return { ok: false, reason: 'refused', text: restartRefusedText(e) };
	}
	if (!bootId) return { ok: false, reason: 'refused', text: restartRefusedText(new Error("HOPS didn't say which start it is, so this page can't tell when it is back")) };
	return { ok: true, bootId };
}

export type RestartAndWaitOutcome = { ok: true } | { ok: false; reason: 'refused' | 'timeout' | 'unsafe'; text: string };

/**
 * Restart HOPS and wait for the new start: the Restart HOPS flow of Settings › Global settings, for
 * pages that don't move HOPS to another port (Settings › Backups, a restore that is still waiting).
 */
export async function restartAndWait(
	request: () => Promise<{ bootId: string }>,
	opts: WaitOptions = {}
): Promise<RestartAndWaitOutcome> {
	const asked = await requestRestart(request);
	if (!asked.ok) return asked;
	const outcome = await waitForRestart(asked.bootId, opts);
	if (outcome.ok) return { ok: true };
	return outcome.reason === 'unsafe' ? { ok: false, reason: 'unsafe', text: START_REFUSED_TEXT } : { ok: false, reason: 'timeout', text: NOT_ANSWERED_TEXT };
}

/** This start's boot id from /api/health, or '' when HOPS doesn't answer with one. */
export async function currentBootId(fetchImpl: typeof fetch = fetch): Promise<string> {
	try {
		const res = await fetchImpl('/api/health', { cache: 'no-store', credentials: 'same-origin' });
		if (!res.ok) return '';
		const body = (await res.json()) as { bootId?: unknown };
		return typeof body.bootId === 'string' ? body.bootId : '';
	} catch {
		return '';
	}
}

/** Wait the whole restart wait without seeing anything (no boot id to tell the new start by). */
export function waitWithoutBootId(ms = 60_000): Promise<void> {
	return new Promise((r) => setTimeout(r, ms));
}

/**
 * After a restart that signed everyone out (a restore): open `path` afresh, which asks to sign in and
 * then shows it with what the new start says. A full load, so nothing from before the restart lingers.
 */
export function openAfterRestart(path: string): void {
	window.location.assign(path);
}

/** One way to restart HOPS by hand: where, what to type, and (optional) how to find a name in it. */
export interface RestartWay {
	how: string;
	command: string;
	note?: string;
}

/**
 * Other ways to restart HOPS, for the server's own operating system and install: what to type, and
 * where. A systemd service is named as the server reports it, never guessed; otherwise the name is a
 * placeholder with how to find it. A user manager is never offered (restarting it ends a session).
 * On Windows and a Mac the server can't tell how it was started, so the service that the install command makes comes
 * first (its line is DEPLOY-DETAILS.md's, Running as a system service), then one set up by hand, each said as what it is.
 */
export function otherRestartWays(rt: RestartRuntime = {}): RestartWay[] {
	const byHand: RestartWay = { how: 'Started by hand in a terminal', command: 'press Ctrl+C there, then start HOPS again the same way' };
	const unit = rt.systemdUnit;
	if (unit && rt.systemdUser) {
		return [
			{
				how: `This HOPS runs as ${unit}, a service of the user it runs as (a terminal on the HOPS computer, signed in as that user; no sudo)`,
				command: `systemctl --user restart ${unit}`
			}
		];
	}
	if (unit) {
		return [
			{ how: `This HOPS runs as the service ${unit} (a terminal on the HOPS computer)`, command: `sudo systemctl restart ${unit}` },
			{ how: 'In a Proxmox container (on the Proxmox host, pct enter <container ID>, then)', command: `systemctl restart ${unit}` }
		];
	}
	const docker: RestartWay[] = [
		{
			how: 'Docker (a terminal on the Docker host)',
			command: 'docker restart <container name>',
			note: 'To find <container name>: type docker ps; the name is in the last column.'
		},
		{ how: 'Docker Compose (a terminal, in the folder with docker-compose.yml)', command: 'docker compose restart' }
	];
	if (rt.container) return docker;
	const powerShell = `(PowerShell opened as administrator on the HOPS computer: ${OPEN_AS_ADMIN})`;
	const windows: RestartWay[] = [
		{ how: `Windows, installed with the install command ${powerShell}`, command: 'Restart-Service HOPSServer' },
		{
			how: `Windows, a service you set up with NSSM, as in the HOPS 3.1.0 guide ${powerShell}`,
			command: 'C:\\hops\\nssm.exe restart <service name>',
			note: "Use your nssm.exe's folder and the name you gave at nssm install (HOPS, if you followed that guide)."
		},
		{ how: 'Started by hand in PowerShell or Command Prompt', command: 'press Ctrl+C there, then start HOPS again the same way' }
	];
	const terminal = '(Terminal on the Mac: press Cmd+Space, type terminal and press Return)';
	const mac: RestartWay[] = [
		{
			how: `Mac, installed with the install command ${terminal}`,
			command: 'sudo launchctl kickstart -k system/lan.hops.server',
			note: "If it asks for a password, type your Mac's: nothing shows as you type it."
		},
		{
			how: `Mac, a launchd job you set up yourself ${terminal}`,
			command: 'sudo launchctl kickstart -k system/<job label>',
			note: "For a job in ~/Library/LaunchAgents, type launchctl kickstart -k gui/$(id -u)/<job label> instead (no sudo). <job label> is the Label in the job's .plist file."
		},
		byHand
	];
	const findUnit = 'To find <service name>: type systemctl list-units --type=service | grep -i hops; the name is the first word on the line (hops.service → hops).';
	const linux: RestartWay[] = [
		{ how: 'Linux, installed with install.sh (a terminal on the HOPS computer)', command: 'sudo systemctl restart <service name>', note: findUnit },
		{ how: 'Proxmox container (on the Proxmox host, pct enter <container ID>, then)', command: 'systemctl restart <service name>', note: findUnit },
		byHand
	];
	if (rt.os === 'windows') return windows;
	if (rt.os === 'darwin') return mac;
	if (rt.os === 'linux') return linux;
	// The server didn't say: every kind of install.
	return [...linux.slice(0, 2), ...docker, ...windows.slice(0, 2), ...mac.slice(0, 2), byHand];
}

/**
 * The page may load the restart probe only from a port that was waiting when the app's document was
 * loaded (csp.go: img-src is read with the document; a page opened later in the app, without a reload,
 * keeps it). The first read of the settings in this document notes which port that was (Task 166 fix
 * round, owner: no reload, nothing saved). A port saved since then can't be checked: the page says so
 * and gives the link, never "hasn't been seen answering".
 */
let portAtLoad: number | null | undefined;

/** Note the port waiting for a restart (null: none) the first time this document reads the settings. */
export function notePortAtLoad(waiting: number | null): void {
	if (portAtLoad === undefined) portAtLoad = waiting;
}

/** Whether this document's picture rule lets the page check `port` (it was waiting when it loaded). */
export function policyCoversPort(port: number): boolean {
	return portAtLoad !== undefined && portAtLoad !== null && portAtLoad === port;
}

/** Tests only: forget the note (a new document). */
export function forgetPortAtLoad(): void {
	portAtLoad = undefined;
}

/**
 * Watches for the browser refusing a picture from `origin` by the page's rule (a securitypolicyviolation):
 * then the check couldn't run, which is never said as "HOPS wasn't seen".
 */
export function watchProbeBlocked(origin: string, doc: Pick<Document, 'addEventListener' | 'removeEventListener'> | null = typeof document === 'undefined' ? null : document) {
	let blocked = false;
	const onViolation = (e: Event) => {
		const uri = (e as SecurityPolicyViolationEvent).blockedURI ?? '';
		if (uri.startsWith(origin)) blocked = true;
	};
	doc?.addEventListener('securitypolicyviolation', onViolation);
	return {
		blocked: () => blocked,
		stop: () => doc?.removeEventListener('securitypolicyviolation', onViolation)
	};
}
