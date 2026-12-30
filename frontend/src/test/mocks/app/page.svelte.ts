// What $app/state is in unit tests. As in SvelteKit, `page` is read-only and reactive: what reads it (a component, an
// effect, a store made from it) follows a change. setPage is the test's navigation: it changes what it is given, and
// everything has followed when it returns, as when SvelteKit's goto has resolved.
import { flushSync } from 'svelte';

interface PageState {
	url: URL;
	params: Record<string, string>;
	route: { id: string | null };
	status: number;
	error: unknown;
	data: Record<string, unknown>;
	form: unknown;
	state: Record<string, unknown>;
	shallow: unknown;
}

const start = (): PageState => ({
	url: new URL('http://localhost/'),
	params: {},
	route: { id: '/' },
	status: 200,
	error: null,
	data: {},
	form: null,
	state: {},
	shallow: null
});

let now = $state.raw(start());

export const page = {
	get url() { return now.url; },
	get params() { return now.params; },
	get route() { return now.route; },
	get status() { return now.status; },
	get error() { return now.error; },
	get data() { return now.data; },
	get form() { return now.form; },
	get state() { return now.state; },
	get shallow() { return now.shallow; }
};

export function setPage(to: Partial<PageState>): void {
	flushSync(() => {
		now = { ...now, ...to };
	});
}
