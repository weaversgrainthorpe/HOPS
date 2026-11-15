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
}

/** Wait until HOPS answers again as a new start (a boot id other than `oldBootId`). */
export async function waitForRestart(oldBootId: string, opts: WaitOptions = {}): Promise<RestartOutcome> {
	const timeout = opts.timeoutMs ?? 60_000;
	const interval = opts.intervalMs ?? 1_000;
	const doFetch = opts.fetchImpl ?? fetch;
	const sleep = opts.sleep ?? ((ms: number) => new Promise<void>((r) => setTimeout(r, ms)));
	const now = opts.now ?? (() => Date.now());
	const until = now() + timeout;
	while (now() < until) {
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

/** The address HOPS will answer on after the restart, when the saved port differs from the one in use. */
export function addressAfterRestart(loc: { protocol: string; hostname: string }, port: number): string {
	const host = loc.hostname.includes(':') ? `[${loc.hostname}]` : loc.hostname;
	return `${loc.protocol}//${host}:${port}/settings/global`;
}

/** Other ways to restart HOPS, by how it was installed: what to type, and where. */
export const OTHER_RESTART_WAYS: readonly { how: string; command: string }[] = [
	{ how: 'Linux, installed with install.sh (a terminal on the HOPS computer)', command: 'sudo systemctl restart hops' },
	{ how: 'Proxmox container (the container\'s console)', command: 'systemctl restart hops' },
	{ how: 'Docker (a terminal on the Docker host; use your container\'s name)', command: 'docker restart hops' },
	{ how: 'Docker Compose (a terminal, in the folder with docker-compose.yml)', command: 'docker compose restart' },
	{ how: 'Windows service with NSSM (PowerShell as Administrator: right-click Start › Terminal (Admin))', command: 'C:\\hops\\nssm.exe restart HOPS' },
	{ how: 'Started by hand in a terminal or Command Prompt', command: 'press Ctrl+C there, then start HOPS again the same way' }
];
