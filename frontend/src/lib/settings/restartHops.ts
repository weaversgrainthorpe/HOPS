/**
 * Restart HOPS from Settings › Global settings: after the server has answered the restart request
 * (with its boot id), wait for /api/health to answer with a different boot id: the new HOPS. Never
 * says "restarted" without seeing it; never waits for ever.
 */
export type RestartOutcome = { ok: true } | { ok: false; reason: 'timeout' };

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
}

/** Wait until HOPS answers again as a new start (a boot id other than `oldBootId`). */
export async function waitForRestart(oldBootId: string, opts: WaitOptions = {}): Promise<RestartOutcome> {
	const timeout = opts.timeoutMs ?? 60_000;
	const interval = opts.intervalMs ?? 1_000;
	const doFetch = opts.fetchImpl ?? fetch;
	const sleep = opts.sleep ?? ((ms: number) => new Promise<void>((r) => setTimeout(r, ms)));
	const now = opts.now ?? (() => Date.now());
	const until = now() + timeout;
	while (now() < until && !opts.stopped?.()) {
		await sleep(interval);
		try {
			const res = await doFetch('/api/health', { cache: 'no-store', credentials: 'same-origin' });
			if (res.ok) {
				const body = (await res.json()) as { bootId?: string };
				if (body.bootId && body.bootId !== oldBootId) return { ok: true };
			}
		} catch {
			// Not answering yet: that is what a restart looks like. Try again.
		}
	}
	return { ok: false, reason: 'timeout' };
}

/** How long one picture may take before it counts as "no answer" (a firewall that drops packets would otherwise hold it for minutes). */
export const LOAD_TIMEOUT_MS = 3_000;

/** Load one picture; true when it loaded (a server answered with it) within LOAD_TIMEOUT_MS. */
function loadImage(url: string): Promise<boolean> {
	return new Promise((resolve) => {
		const img = new Image();
		let timer: ReturnType<typeof setTimeout> | undefined;
		const done = (ok: boolean) => {
			clearTimeout(timer);
			img.onload = img.onerror = null;
			if (!ok) img.src = ''; // stop a load still hanging
			resolve(ok);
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
	load?: (url: string) => Promise<boolean>;
	sleep?: (ms: number) => Promise<void>;
	now?: () => number;
	/** Stop early (the other address answered first). */
	stopped?: () => boolean;
}

/**
 * Wait until a NEW start of HOPS answers at another address (a new port). The page can't read another
 * origin's API (the content security policy allows it to connect only to its own address), but it may
 * show pictures from anywhere: /api/restart-probe.png?not=<the boot id before the restart> is a picture
 * only HOPS serves, and only once it has started again. Another program on that port, or the old HOPS,
 * gives no picture. False when none loaded (or the wait was stopped): never "answers" without seeing it.
 */
export async function waitForAddress(origin: string, oldBootId: string, opts: ProbeOptions = {}): Promise<boolean> {
	const timeout = opts.timeoutMs ?? 60_000;
	const interval = opts.intervalMs ?? 1_000;
	const load = opts.load ?? loadImage;
	const sleep = opts.sleep ?? ((ms: number) => new Promise<void>((r) => setTimeout(r, ms)));
	const now = opts.now ?? (() => Date.now());
	const until = now() + timeout;
	while (now() < until && !opts.stopped?.()) {
		await sleep(interval);
		if (opts.stopped?.()) return false;
		if (await load(`${origin}/api/restart-probe.png?not=${encodeURIComponent(oldBootId)}&t=${now()}`)) return true;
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
	/** The systemd service HOPS runs as ("hops-staging"); absent when it isn't one or the name can't be read. */
	systemdUnit?: string;
}

/** Said when HOPS refused or didn't answer the restart request: nothing changed. */
export function restartRefusedText(e: unknown): string {
	return `HOPS didn't restart: ${e instanceof Error && e.message ? e.message : 'the request failed'}. Nothing changed.`;
}

/** Said when HOPS hasn't answered as a new start within the wait. */
export const NOT_ANSWERED_TEXT =
	"HOPS hasn't answered for a minute. It may still be starting, or it couldn't start itself again: restart it the way you installed it (Other ways to restart HOPS, below), then reload this page.";

export type RestartAndWaitOutcome = { ok: true } | { ok: false; reason: 'refused' | 'timeout'; text: string };

/**
 * Restart HOPS and wait for the new start: the Restart HOPS flow of Settings › Global settings, for
 * pages that don't move HOPS to another port (Settings › Backups, a restore that is still waiting).
 */
export async function restartAndWait(
	request: () => Promise<{ bootId: string }>,
	opts: WaitOptions = {}
): Promise<RestartAndWaitOutcome> {
	let bootId: string;
	try {
		bootId = (await request()).bootId;
	} catch (e) {
		return { ok: false, reason: 'refused', text: restartRefusedText(e) };
	}
	if (!bootId) return { ok: false, reason: 'refused', text: restartRefusedText(new Error("HOPS didn't say which start it is, so this page can't tell when it is back")) };
	const outcome = await waitForRestart(bootId, opts);
	return outcome.ok ? { ok: true } : { ok: false, reason: 'timeout', text: NOT_ANSWERED_TEXT };
}

/**
 * After a restart that signed everyone out (a restore): open `path` afresh, which asks to sign in and
 * then shows it with what the new start says. A full load, so nothing from before the restart lingers.
 */
export function openAfterRestart(path: string): void {
	window.location.assign(path);
}

/**
 * Other ways to restart HOPS, by how it was installed: what to type, and where. A systemd service is
 * named as the server reports it, never guessed; when HOPS isn't one (or can't tell), the name is a
 * placeholder with how to find it.
 */
export function otherRestartWays(rt: RestartRuntime = {}): { how: string; command: string }[] {
	const unit = rt.systemdUnit;
	if (unit) {
		return [
			{ how: `This HOPS runs as the service ${unit} (a terminal on the HOPS computer)`, command: `sudo systemctl restart ${unit}` },
			{ how: 'In a Proxmox container (on the Proxmox host, pct enter <container ID>, then)', command: `systemctl restart ${unit}` }
		];
	}
	const docker = [
		{ how: 'Docker (a terminal on the Docker host; docker ps lists the container names)', command: 'docker restart <container name>' },
		{ how: 'Docker Compose (a terminal, in the folder with docker-compose.yml)', command: 'docker compose restart' }
	];
	if (rt.container) return docker;
	const findUnit = "systemctl list-units --type=service | grep -i hops shows the service's name";
	return [
		{ how: `Linux, installed with install.sh (a terminal on the HOPS computer; ${findUnit})`, command: 'sudo systemctl restart <service name>' },
		{ how: `Proxmox container (on the Proxmox host, pct enter <container ID>, then; ${findUnit})`, command: 'systemctl restart <service name>' },
		...docker,
		{ how: 'Windows service with NSSM (PowerShell as Administrator: right-click Start › Terminal (Admin))', command: 'C:\\hops\\nssm.exe restart HOPS' },
		{ how: 'Started by hand in a terminal or Command Prompt', command: 'press Ctrl+C there, then start HOPS again the same way' }
	];
}
