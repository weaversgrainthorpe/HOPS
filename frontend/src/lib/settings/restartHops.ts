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

/** Other ways to restart HOPS, by how it was installed: what to type, and where. */
export const OTHER_RESTART_WAYS: readonly { how: string; command: string }[] = [
	{ how: 'Linux, installed with install.sh (a terminal on the HOPS computer)', command: 'sudo systemctl restart hops' },
	{ how: 'Proxmox container (on the Proxmox host, pct enter <container ID>, then)', command: 'systemctl restart hops' },
	{ how: 'Docker (a terminal on the Docker host; use your container\'s name)', command: 'docker restart hops' },
	{ how: 'Docker Compose (a terminal, in the folder with docker-compose.yml)', command: 'docker compose restart' },
	{ how: 'Windows service with NSSM (PowerShell as Administrator: right-click Start › Terminal (Admin))', command: 'C:\\hops\\nssm.exe restart HOPS' },
	{ how: 'Started by hand in a terminal or Command Prompt', command: 'press Ctrl+C there, then start HOPS again the same way' }
];
