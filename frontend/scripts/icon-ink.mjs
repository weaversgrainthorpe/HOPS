// @ts-nocheck: a plain build script (node), type-checked by its tests, not by svelte-check.
// How light a built-in icon's ink is, measured from its SVG text (no drawing), and which member of a
// light/dark icon family suits a dark or a light background. Used by generate-icon-variants.mjs at
// build time; pure functions, so the tests run them on the real icons (iconVariants.test.ts).
//
// The measure: every painted shape's fill and stroke colour (attributes, style="", <style> rules by
// class, id or element name, inherited from groups, gradients as the mean of their stops), with an unset
// fill painting black as in SVG. Each colour counts once per shape that uses it (times its opacity),
// and the icon's ink lightness is the weighted mean CIE L* (0 black – 100 white).

const NAMED = {
	black: '#000000', white: '#ffffff', red: '#ff0000', green: '#008000', blue: '#0000ff', yellow: '#ffff00',
	orange: '#ffa500', purple: '#800080', gray: '#808080', grey: '#808080', silver: '#c0c0c0', maroon: '#800000',
	navy: '#000080', teal: '#008080', olive: '#808000', lime: '#00ff00', aqua: '#00ffff', cyan: '#00ffff',
	fuchsia: '#ff00ff', magenta: '#ff00ff', pink: '#ffc0cb', brown: '#a52a2a', gold: '#ffd700',
	darkgray: '#a9a9a9', darkgrey: '#a9a9a9', lightgray: '#d3d3d3', lightgrey: '#d3d3d3', dimgray: '#696969',
	dimgrey: '#696969', whitesmoke: '#f5f5f5', gainsboro: '#dcdcdc', darkblue: '#00008b', darkred: '#8b0000',
	darkgreen: '#006400', crimson: '#dc143c', tomato: '#ff6347', coral: '#ff7f50', indigo: '#4b0082',
	violet: '#ee82ee', skyblue: '#87ceeb', steelblue: '#4682b4', royalblue: '#4169e1', slategray: '#708090',
	slategrey: '#708090', darkslategray: '#2f4f4f', darkslategrey: '#2f4f4f', ivory: '#fffff0', snow: '#fffafa',
	beige: '#f5f5dc', tan: '#d2b48c', khaki: '#f0e68c', salmon: '#fa8072', orangered: '#ff4500',
	dodgerblue: '#1e90ff', deepskyblue: '#00bfff', forestgreen: '#228b22', seagreen: '#2e8b57',
	limegreen: '#32cd32', chartreuse: '#7fff00', turquoise: '#40e0d0', firebrick: '#b22222', chocolate: '#d2691e',
	sienna: '#a0522d', midnightblue: '#191970', lightblue: '#add8e6', lightgreen: '#90ee90', ghostwhite: '#f8f8ff',
	aliceblue: '#f0f8ff', mintcream: '#f5fffa', honeydew: '#f0fff0', azure: '#f0ffff', lavender: '#e6e6fa'
};

/** [r, g, b] 0–255 of a CSS colour, or null for none / unknown / a paint server. */
export function parseColour(v) {
	if (typeof v !== 'string') return null;
	let s = v.trim().toLowerCase().replace(/\s*!important$/, '');
	if (NAMED[s]) s = NAMED[s];
	let m = /^#([0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})$/.exec(s);
	if (m) {
		const h = m[1].length <= 4 ? [...m[1].slice(0, 3)].map((c) => c + c).join('') : m[1].slice(0, 6);
		const n = parseInt(h, 16);
		return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
	}
	m = /^rgba?\(\s*([\d.]+)(%?)[\s,]+([\d.]+)(%?)[\s,]+([\d.]+)(%?)/.exec(s);
	if (m) {
		const ch = (x, pct) => Math.max(0, Math.min(255, pct ? (parseFloat(x) * 255) / 100 : parseFloat(x)));
		return [ch(m[1], m[2]), ch(m[3], m[4]), ch(m[5], m[6])];
	}
	return null;
}

/** CIE L* (0–100) of an sRGB colour. */
export function lightness([r, g, b]) {
	const lin = (x) => {
		const c = x / 255;
		return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
	};
	const y = 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
	return y > 216 / 24389 ? 116 * Math.cbrt(y) - 16 : (24389 / 27) * y;
}

const SHAPES = new Set(['path', 'rect', 'circle', 'ellipse', 'polygon', 'polyline', 'line', 'text']);
// Shapes inside these never paint by themselves (clip outlines, masks, definitions).
const HIDDEN = new Set(['defs', 'clippath', 'mask', 'symbol', 'marker', 'pattern', 'lineargradient', 'radialgradient', 'filter', 'metadata', 'title', 'desc']);
const PAINT_PROPS = ['fill', 'stroke', 'color', 'opacity', 'fill-opacity', 'stroke-opacity', 'stop-color', 'display'];
const INHERITED = ['fill', 'stroke', 'color', 'fill-opacity', 'stroke-opacity'];

function attrsOf(s) {
	const out = {};
	for (const m of s.matchAll(/([\w:-]+)\s*=\s*("([^"]*)"|'([^']*)')/g)) out[m[1].toLowerCase()] = m[3] ?? m[4] ?? '';
	return out;
}

function declsOf(s) {
	const out = {};
	for (const d of s.split(';')) {
		const i = d.indexOf(':');
		if (i < 0) continue;
		const k = d.slice(0, i).trim().toLowerCase();
		if (PAINT_PROPS.includes(k)) out[k] = d.slice(i + 1).trim();
	}
	return out;
}

/** The <style> rules as [selector, declarations] (simple selectors only: .class, #id, element). */
function cssRules(svg) {
	const rules = [];
	for (const m of svg.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/gi)) {
		const css = m[1].replace(/<!\[CDATA\[|\]\]>/g, '').replace(/\/\*[\s\S]*?\*\//g, '');
		for (const r of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
			const decls = declsOf(r[2]);
			if (!Object.keys(decls).length) continue;
			for (const sel of r[1].split(',')) rules.push([sel.trim(), decls]);
		}
	}
	return rules;
}

/** A selector ruleMatches can read: *, or an element name with .classes / #ids (no descendants). */
const SIMPLE_SELECTOR = /^(\*|([a-z][\w-]*)?((?:[.#][\w-]+)*))$/i;

function ruleMatches(sel, tag, a) {
	if (sel === '*') return true;
	const m = /^([a-z][\w-]*)?((?:[.#][\w-]+)*)$/i.exec(sel);
	if (!m) return false;
	if (m[1] && m[1].toLowerCase() !== tag) return false;
	const classes = (a.class ?? '').split(/\s+/).filter(Boolean);
	for (const p of m[2].matchAll(/([.#])([\w-]+)/g)) {
		if (p[1] === '.' && !classes.includes(p[2])) return false;
		if (p[1] === '#' && a.id !== p[2]) return false;
	}
	return Boolean(m[1] || m[2]);
}

/** An element's own paint properties: presentation attributes, then <style> rules, then style="". */
function ownProps(tag, a, rules) {
	const p = {};
	for (const k of PAINT_PROPS) if (a[k] != null) p[k] = a[k];
	for (const [sel, decls] of rules) if (ruleMatches(sel, tag, a)) Object.assign(p, decls);
	if (a.style) Object.assign(p, declsOf(a.style));
	return p;
}

const num = (v, d) => {
	const n = parseFloat(v);
	return Number.isFinite(n) ? Math.max(0, Math.min(1, String(v).trim().endsWith('%') ? n / 100 : n)) : d;
};

/**
 * The icon's ink lightness: { l }, the weighted mean L* (0–100); null when nothing paints or the
 * icon uses something this measure can't follow. When the bottom shape covers the whole icon, l is
 * that shape's colour alone.
 */
export function measureInk(svg) {
	svg = svg.replace(/<!--[\s\S]*?-->/g, '');
	// What this measure can't follow gives no answer (the family is then left out, never guessed):
	// <use> (paint drawn from elsewhere), <image> (a picture inside), and CSS selectors it can't
	// match (descendant, child, attribute…) that set a colour.
	if (/<(use|image)\b/i.test(svg)) return { l: null };
	const rules = cssRules(svg);
	if (rules.some(([sel]) => !SIMPLE_SELECTOR.test(sel))) return { l: null };
	// A tag ends at the first > outside a quoted attribute value.
	const tags = [...svg.matchAll(/<(\/?)([a-zA-Z][\w:-]*)((?:[^>"']|"[^"]*"|'[^']*')*?)(\/?)>/g)];

	// Pass 1: gradients (their stops' mean L*), following href to another gradient.
	const grads = {};
	const hrefs = {};
	let cur = null;
	for (const [, close, rawTag, rest, self] of tags) {
		const tag = rawTag.toLowerCase();
		if (tag === 'lineargradient' || tag === 'radialgradient') {
			if (close) { cur = null; continue; }
			const a = attrsOf(rest);
			if (a.id) {
				grads[a.id] = [];
				const h = a.href ?? a['xlink:href'];
				if (h?.startsWith('#')) hrefs[a.id] = h.slice(1);
				cur = self ? null : a.id;
			}
		} else if (tag === 'stop' && cur && !close) {
			const a = attrsOf(rest);
			const p = ownProps('stop', a, rules);
			const c = parseColour(p['stop-color'] ?? 'black');
			if (c) grads[cur].push(lightness(c));
		}
	}
	const gradL = (id, depth = 0) => {
		const g = grads[id];
		if (!g) return null;
		if (!g.length && hrefs[id] && depth < 5) return gradL(hrefs[id], depth + 1);
		return g.length ? g.reduce((s, x) => s + x, 0) / g.length : null;
	};
	const paintL = (v, color) => {
		if (v == null) return null;
		const s = v.trim().toLowerCase();
		if (s === 'none' || s === 'transparent') return null;
		const u = /^url\(\s*['"]?#([^'")\s]+)['"]?\s*\)/.exec(s);
		if (u) return gradL(u[1]);
		if (s === 'currentcolor') {
			const c = parseColour(color ?? 'black');
			return c ? lightness(c) : null;
		}
		const c = parseColour(s);
		return c ? lightness(c) : null;
	};

	// The drawing area, to spot a backdrop: a rect, circle or ellipse that covers (almost) all of it.
	const svgTag = /<svg\b([^>]*)>/i.exec(svg);
	const sa = svgTag ? attrsOf(svgTag[1]) : {};
	const vb = (sa.viewbox ?? '').trim().split(/[\s,]+/).map(Number);
	const areaW = vb.length === 4 && vb[2] > 0 ? vb[2] : parseFloat(sa.width) || 0;
	const areaH = vb.length === 4 && vb[3] > 0 ? vb[3] : parseFloat(sa.height) || 0;
	const len = (v, full) => {
		if (v == null) return 0;
		const n = parseFloat(v);
		if (!Number.isFinite(n)) return 0;
		return String(v).trim().endsWith('%') ? (n * full) / 100 : n;
	};
	const covers = (tag, a) => {
		if (!areaW || !areaH) return false;
		const near = (x, full) => x >= 0.9 * full;
		if (tag === 'rect') return near(len(a.width, areaW), areaW) && near(len(a.height, areaH), areaH);
		if (tag === 'circle') return near(2 * len(a.r, Math.min(areaW, areaH)), Math.min(areaW, areaH));
		if (tag === 'ellipse') return near(2 * len(a.rx, areaW), areaW) && near(2 * len(a.ry, areaH), areaH);
		return false;
	};

	// Pass 2: every painted shape, with inherited paint from its groups. A painted value that can't be
	// read (fill="#ffffff000") is ignored, as a browser ignores it: the inherited paint stays.
	const stack = [{ fill: 'black', stroke: 'none', color: 'black', 'fill-opacity': '1', 'stroke-opacity': '1', opacity: 1, hidden: 0 }];
	const readable = (v) => {
		const s = v.trim().toLowerCase();
		return s === 'none' || s === 'transparent' || s === 'currentcolor' || s.startsWith('url(') || parseColour(s) != null;
	};
	let sum = 0;
	let weight = 0;
	let first = true;
	for (const [, close, rawTag, rest, self] of tags) {
		const tag = rawTag.toLowerCase();
		if (close) {
			if (stack.length > 1) stack.pop();
			continue;
		}
		const parent = stack[stack.length - 1];
		const a = attrsOf(rest);
		const own = ownProps(tag, a, rules);
		const ctx = { ...parent, opacity: parent.opacity * num(own.opacity, 1), hidden: parent.hidden + (HIDDEN.has(tag) || own.display === 'none' ? 1 : 0) };
		for (const k of INHERITED) {
			const v = own[k];
			if (v == null || v === 'inherit') continue;
			if ((k === 'fill' || k === 'stroke' || k === 'color') && !readable(v)) continue;
			ctx[k] = v;
		}
		if (SHAPES.has(tag) && !ctx.hidden) {
			const fl = tag === 'line' ? null : paintL(ctx.fill, ctx.color);
			const sl = paintL(ctx.stroke, ctx.color);
			const fw = ctx.opacity * num(ctx['fill-opacity'], 1);
			// The bottom shape fills the whole icon (a disc or a square behind the logo): its colour is
			// what meets the background, so it alone is the icon's ink.
			if (first && fl != null && fw >= 0.5 && covers(tag, a)) return { l: fl };
			if (fl != null) {
				sum += fl * fw;
				weight += fw;
			}
			if (sl != null) {
				const w = ctx.opacity * num(ctx['stroke-opacity'], 1);
				sum += sl * w;
				weight += w;
			}
			if (fl != null || sl != null) first = false;
		}
		if (!self) stack.push(ctx);
	}
	return { l: weight > 0 ? sum / weight : null };
}

/** How far apart (in L*) a family's lightest and darkest members must be to switch between them. */
export const MIN_SPREAD = 25;

/**
 * A family's members are `base`, `base-light` and `base-dark` (those that exist; at least two).
 * Returns the family's bare names grouped by base.
 */
export function familiesOf(names) {
	const set = new Set(names);
	const fams = new Map();
	for (const n of names) {
		const base = n.replace(/-(light|dark)$/, '');
		const members = [base, `${base}-light`, `${base}-dark`].filter((m) => set.has(m));
		if (members.length >= 2) fams.set(base, members);
	}
	return fams;
}

/**
 * The member that suits a dark background (the lightest ink) and a light one (the darkest ink), from
 * each member's measured L*; null when they are too close to tell (MIN_SPREAD) or one can't be measured.
 */
export function chooseVariants(measured) {
	const known = Object.entries(measured).filter(([, l]) => l != null);
	if (known.length < 2 || known.length !== Object.keys(measured).length) return null;
	known.sort((x, y) => x[1] - y[1] || (x[0] < y[0] ? -1 : 1));
	const [darkest, dl] = known[0];
	const [lightest, ll] = known[known.length - 1];
	if (ll - dl < MIN_SPREAD) return null;
	return { onDark: lightest, onLight: darkest };
}
