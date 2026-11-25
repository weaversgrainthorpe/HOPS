import type { BrowserContext, Page, Route } from '@playwright/test';

// Task 171 (Ruling R1, owner 2026-11-25: "NO links to internet icons, pictures. they are ALL to be
// internal to hops! without exception"): nothing HOPS draws may come from outside HOPS. Specs use this
// to refuse, and record, every request that leaves HOPS's own address, so a spec fails on any attempt.

/** Whether a request leaves HOPS: an http(s) address on any other origin than the page's HOPS. */
export function leavesHops(url: URL, hopsOrigin: string): boolean {
	return (url.protocol === 'http:' || url.protocol === 'https:') && url.origin !== hopsOrigin;
}

/**
 * Refuses every request that leaves HOPS (the test server's own address) and records it. A page or
 * a whole context (its pop-ups and frames too). Returns the list the spec checks is empty.
 */
export async function refuseOutsideHops(target: Page | BrowserContext, hopsBase: string): Promise<string[]> {
	const origin = new URL(hopsBase).origin;
	const attempts: string[] = [];
	await target.route(
		(url) => leavesHops(url, origin),
		(route: Route) => {
			attempts.push(`${route.request().resourceType()} ${route.request().url()}`);
			return route.abort('blockedbyclient');
		}
	);
	return attempts;
}

/**
 * The page security policy refuses most outside loads before they become requests, so the route
 * above never sees them: this records each such refusal too (an attempt is an attempt). Every page
 * of the context reports its `securitypolicyviolation` events.
 */
export async function watchPolicyRefusals(context: BrowserContext): Promise<string[]> {
	const seen: string[] = [];
	await context.exposeBinding('__hopsPolicyRefusal', (_src, v: string) => {
		seen.push(v);
	});
	await context.addInitScript(() => {
		document.addEventListener('securitypolicyviolation', (e) => {
			(window as unknown as { __hopsPolicyRefusal: (v: string) => void }).__hopsPolicyRefusal(`${e.violatedDirective} refused ${e.blockedURI || '(inline)'}`);
		});
	});
	return seen;
}

/** An answer from HOPS's own icon address, parsed: /api/icons/iconify/<prefix>.json?icons=a,b */
export interface HopsIconRequest {
	prefix: string;
	names: string[];
}

export const HOPS_ICON_ROUTE = '**/api/icons/iconify/**';

export function parseHopsIconRequest(url: string): HopsIconRequest {
	const u = new URL(url);
	const file = u.pathname.split('/').pop() ?? '';
	return { prefix: file.replace(/\.json$/, ''), names: (u.searchParams.get('icons') || '').split(',').filter(Boolean) };
}
