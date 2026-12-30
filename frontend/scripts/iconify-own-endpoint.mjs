// A Vite plugin (Task 171): the icon component (@iconify/svelte) names three outside icon services
// as its default sources. HOPS never fetches an icon from outside (TENETS.md tenets 3 and 10, Ruling
// R1): every built-in set is sent by HOPS itself (#lib/icons/hopsIcons) and the component's own fetch
// answers "not found" without a request (#lib/icons/iconSets). So the shipped page must not even carry
// those addresses: this rewrites the component's default source to HOPS's own icon address, and
// drops the two fallbacks, as the module is built.
//
// If the component's code ever changes so the rewrite finds nothing to change, the build FAILS, never
// passes over it quietly (the no-outside-assets-build guard would then also find the addresses).

const MODULE = /[\\/]@iconify[\\/]svelte[\\/]dist[\\/]functions\.js$/;

/** Each rewrite: what the component ships, and what HOPS builds instead. */
export const REWRITES = [
	// The two fallback services: none.
	{ from: '["https://api.simplesvg.com", "https://api.unisvg.com"]', to: '[]' },
	// The default service: HOPS's own icon address (GET /api/icons/iconify/<prefix>.json?icons=…).
	{ from: '"https://api.iconify.design"', to: '"/api/icons/iconify"' }
];

/**
 * The module's code with every rewrite made; throws when one finds nothing to change.
 * @param {string} code
 * @param {string} [id]
 * @returns {string}
 */
export function rewriteIconifyHosts(code, id = '@iconify/svelte') {
	let out = code;
	for (const { from, to } of REWRITES) {
		if (!out.includes(from)) {
			throw new Error(
				`iconify-own-endpoint: ${id} no longer contains ${from}, so HOPS can't point the icon component at its own icons. ` +
					'Update scripts/iconify-own-endpoint.mjs for this version of @iconify/svelte.'
			);
		}
		out = out.split(from).join(to);
	}
	return out;
}

/** @returns {import('vite').Plugin} */
export default function iconifyOwnEndpoint() {
	let seen = false;
	let building = false;
	return {
		name: 'hops-iconify-own-endpoint',
		enforce: 'pre',
		/** @param {import('vite').ResolvedConfig} config */
		configResolved(config) {
			building = config.command === 'build';
		},
		/**
		 * @param {string} code
		 * @param {string} id
		 */
		transform(code, id) {
			if (!MODULE.test(id.split('?')[0])) return null;
			seen = true;
			return { code: rewriteIconifyHosts(code, id), map: null };
		},
		/** @param {Error} [err] */
		buildEnd(err) {
			// A build that never met the module (it moved) fails too: never a page built past the check.
			if (!err && building && !seen) {
				this.error('iconify-own-endpoint: the icon component (@iconify/svelte/dist/functions.js) was never built, so its outside addresses were not checked.');
			}
		}
	};
}
