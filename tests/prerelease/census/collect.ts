// The census's in-page measurer. collectInPage runs inside the browser (page.evaluate), so it must
// stay self-contained: no imports, no helpers from outside the function body.
//
// For every rendered element inside the state's scope it decides a ROLE (link, button kind, heading,
// hint, problem text, field, chip, badge, menu item, toast, card, …) and records the computed look
// that matters for that role. It also finds clipped text, text below the WCAG contrast minimum and
// icon-only buttons without an accessible name or a hover name, and resolves the rulebook's
// expected values (CSS expressions such as `var(--text-secondary)`) in this theme so the report
// can compare like with like.

export interface CensusElement {
  role: string;
  sel: string;
  text: string;
  look: Record<string, string>;
}

export interface ClipFinding {
  sel: string;
  role: string;
  text: string;
  how: string;
  /** The full text is reachable on hover and keyboard focus: a `title`, or a HOPS pop-up (HOVER_POPUP). */
  hasTitle: boolean;
}

export interface ContrastFinding {
  sel: string;
  role: string;
  text: string;
  ratio: number;
  need: number;
  fg: string;
  bg: string;
  size: string;
  weight: string;
}

export interface IconButtonFinding {
  sel: string;
  accessibleName: string;
  hoverName: string;
  missing: string[];
}

export interface CollectResult {
  scopeFound: boolean;
  scopeSelector: string;
  elements: CensusElement[];
  clipped: ClipFinding[];
  contrast: ContrastFinding[];
  contrastUnmeasured: { sel: string; text: string; why: string }[];
  contrastExempt: number;
  iconButtons: IconButtonFinding[];
  iconButtonCount: number;
  textCount: number;
  expected: Record<string, Record<string, string>>;
  undefinedTokens: string[];
}

export interface CollectArgs {
  scope: string | null;
  /** role -> { property -> CSS expression }, from rulebook-map.ts */
  expect: Record<string, Record<string, string>>;
  /** The size can point and hover (a hover card can open). False at phone size: a touch never opens one. */
  hoverCapable: boolean;
}

export function collectInPage(args: CollectArgs): CollectResult {
  const ROLE_RULES: Array<[string, string]> = [
    ['toast', '.toast'],
    ['dialog', '[role=dialog], [role=alertdialog]'],
    ['menu', '[role=menu], [role=listbox]'],
    // Rulebook 35: the warning pop-up is a solid warning fill, not a hover card.
    ['warning-pop', '.reveal-note-pop'],
    ['hover-card', '.hover-card, [role=tooltip], .preview-pop'],
    ['menu-item', '[role=menuitem], [role=menuitemradio], [role=menuitemcheckbox], [role=option]'],
    ['tab', '[role=tab]'],
    ['chip', '.filter-toggles button, .chip, .chips button'],
    ['badge', '.badge, [class*="pill"]:not(button)'],
    // button-icon is decided by content (see below), before the kinds.
    ['button-primary', '.btn-primary'],
    ['button-secondary', '.btn-secondary'],
    ['button-danger', '.btn-danger'],
    ['button-warning', '.btn-warning'],
    ['button-other', 'button, [role=button], input[type=button], input[type=submit], input[type=reset]'],
    ['link-nav', 'nav a[href], .navbar a[href], [role=navigation] a[href], .side-item[href]'],
    // Rulebook 1: a link inside problem, warning or information text takes the colour around it.
    ['link-in-tone', ':is(.status-banner, [class*="alert-"], .info-box, .field-error, .lede-aside, .toast) a[href]'],
    ['link', 'a[href]'],
    ['page-title', 'h2.section-title'],
    ['sub-title', 'h3.sub-title'],
    ['heading-h1', 'h1'],
    ['heading-h2', 'h2'],
    ['heading-h3', 'h3'],
    ['heading-h4', 'h4, h5, h6'],
    ['field-checkbox', 'input[type=checkbox]'],
    ['field-radio', 'input[type=radio]'],
    ['field-range', 'input[type=range]'],
    ['field-search', 'input[type=search]'],
    ['field-select', 'select'],
    ['field-text', 'input:not([type=hidden]):not([type=file]):not([type=color]):not([type=checkbox]):not([type=radio]):not([type=range]), textarea'],
    // Rulebook 19: a choice label beside a tick box or radio is normal weight; a field label is bold.
    ['label-choice', 'label:has(> input[type=checkbox]), label:has(> input[type=radio])'],
    ['label', 'label, legend'],
    ['problem', '.field-error, .alert-error, .error, .problem, .form-error, .error-text, .err'],
    ['warning', '.alert-warning, .status-banner:not(.tone-info):not(.tone-error), .warnings, .lede-aside, .warning'],
    ['info', '.info-box, .tone-info, .alert-info'],
    ['success', '.alert-success, .ok, .success'],
    ['lede', '.lede'],
    ['empty-state', '.empty-state'],
    ['hint', '.hint, .note, .muted, .help-text, .description, small'],
    ['code', 'code, pre, kbd, .mono'],
    ['card', '.card, .panel, .report-group, .data-table'],
    ['table-header', 'th'],
    ['body-text', 'p']
  ];
  const BUTTONISH = 'button, [role=button], a.btn, a[class*="btn-"], input[type=button], input[type=submit]';
  const SIZE_ROLES = /^(button|chip|badge|tab|menu-item|field)/;
  const CLIP_ROLES = /^(button|chip|badge|tab|menu-item|field|label|link)/;

  // ---- colours: normalise any CSS colour through a 1×1 canvas (handles color-mix, oklch, …)
  // A hover name: a native `title`, or a HOPS pop-up that shows it on hover and keyboard focus: the tiles'
  // and folders' hover card, PreviewThumb's popover, the connection dot's tooltip. They mark their element
  // with data-hover-popup (frontend utils/hoverCard.ts HOVER_POPUP_ATTR) and never carry a title as well
  // (rulebook 33); a frontend vitest (hoverPopupMarks.test.ts) checks every static mark opens a pop-up.
  // The hover card shows only the item's name and description, so a clipped text is excused by it only
  // when it IS that name or description (CARD_TEXT), and only where a hover card can open (not at phone
  // size: a touch never opens one).
  const CARD_TEXT = '.tc-name, .tc-desc, .chip-name, .title-text, .collapsed-name';
  const shownByCard = (e: Element) => args.hoverCapable && e.matches(CARD_TEXT) && !!e.closest('[data-hover-popup]');
  const hoverNamed = (e: Element) => !!e.closest('[title]') || shownByCard(e);
  const probe = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
  const colourCache = new Map<string, number[]>();
  const rgba = (css: string): number[] => {
    const hit = colourCache.get(css);
    if (hit) return hit;
    probe.clearRect(0, 0, 1, 1);
    probe.fillStyle = 'rgba(0,0,0,0)';
    probe.fillStyle = css;
    probe.fillRect(0, 0, 1, 1);
    const d = Array.from(probe.getImageData(0, 0, 1, 1).data);
    const out = [d[0], d[1], d[2], d[3] / 255];
    colourCache.set(css, out);
    return out;
  };
  const hex = (c: number[]) =>
    '#' + c.slice(0, 3).map((x) => Math.round(x).toString(16).padStart(2, '0')).join('') + (c[3] < 0.999 ? `/${c[3].toFixed(2)}` : '');
  const colour = (css: string) => {
    const c = rgba(css);
    return c[3] === 0 ? 'transparent' : hex(c);
  };
  const over = (top: number[], bottom: number[]) => {
    const a = top[3];
    return [0, 1, 2].map((i) => top[i] * a + bottom[i] * (1 - a)).concat([1]);
  };
  /** `top` over a see-through `bottom`: the combined layer, still see-through (source-over). */
  const overAlpha = (top: number[], bottom: number[]) => {
    const a = top[3] + bottom[3] * (1 - top[3]);
    if (a <= 0) return [0, 0, 0, 0];
    return [0, 1, 2].map((i) => (top[i] * top[3] + bottom[i] * bottom[3] * (1 - top[3])) / a).concat([a]);
  };
  const lum = (c: number[]) => {
    const [r, g, b] = c.slice(0, 3).map((x) => {
      const s = x / 255;
      return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * b;
  };
  const ratio = (a: number[], b: number[]) => {
    const x = lum(a), y = lum(b);
    return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
  };

  // ---- small helpers
  const px = (v: string) => {
    const n = parseFloat(v);
    return Number.isFinite(n) ? `${Math.round(n * 10) / 10}px` : v;
  };
  const four = (a: string, b: string, c: string, d: string) => (a === b && b === c && c === d ? a : a === c && b === d ? `${a} ${b}` : `${a} ${b} ${c} ${d}`);
  const visible = (e: Element) => {
    const he = e as HTMLElement;
    if (!he.checkVisibility || !he.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })) return false;
    const r = he.getBoundingClientRect();
    // Visually hidden text for screen readers (.sr-only: 1×1 and clipped) is not on screen.
    return r.width > 1 && r.height > 1;
  };
  const ownText = (e: Element) => {
    let t = '';
    for (const n of Array.from(e.childNodes)) if (n.nodeType === 3) t += n.textContent ?? '';
    return t.replace(/\s+/g, ' ').trim();
  };
  const shownText = (e: Element) => ((e as HTMLElement).innerText ?? e.textContent ?? '').replace(/\s+/g, ' ').trim();
  const snippet = (s: string) => (s.length > 60 ? s.slice(0, 57) + '…' : s);
  const cleanClasses = (e: Element) =>
    Array.from(e.classList)
      .filter((c) => !/^svelte-/.test(c) && !/^s-[A-Za-z0-9_-]{6,}$/.test(c))
      .slice(0, 3);
  const step = (e: Element) => {
    let s = e.tagName.toLowerCase();
    if (e.id && !/\d{3,}|[0-9a-f]{8}/.test(e.id)) return `${s}#${e.id}`;
    const cls = cleanClasses(e);
    if (cls.length) s += '.' + cls.join('.');
    const role = e.getAttribute('role');
    if (role && !cls.length) s += `[role=${role}]`;
    return s;
  };
  const selectorOf = (e: Element) => {
    const parts: string[] = [];
    let cur: Element | null = e;
    for (let i = 0; cur && cur !== document.body && i < 4; i++) {
      parts.unshift(step(cur));
      if (cur.id && !/\d{3,}|[0-9a-f]{8}/.test(cur.id)) break;
      cur = cur.parentElement;
    }
    const label = e.getAttribute('aria-label');
    return parts.join(' > ') + (label ? ` [aria-label="${snippet(label)}"]` : '');
  };

  // ---- accessible name and hover name of a button (good enough for icon-only buttons)
  const accName = (e: Element) => {
    const al = e.getAttribute('aria-label');
    if (al && al.trim()) return al.trim();
    const lb = e.getAttribute('aria-labelledby');
    if (lb) {
      const t = lb.split(/\s+/).map((id) => document.getElementById(id)?.textContent ?? '').join(' ').trim();
      if (t) return t;
    }
    const t = shownText(e);
    if (t) return t;
    for (const img of Array.from(e.querySelectorAll('img[alt]'))) if (img.getAttribute('alt')?.trim()) return img.getAttribute('alt')!.trim();
    for (const svg of Array.from(e.querySelectorAll('svg'))) {
      const a = svg.getAttribute('aria-label') || svg.querySelector('title')?.textContent;
      if (a && a.trim()) return a.trim();
    }
    const title = e.getAttribute('title');
    return title && title.trim() ? title.trim() : '';
  };
  const isIconOnly = (e: Element) =>
    e.matches(BUTTONISH) && !shownText(e) && !!e.querySelector('svg, img, [class*="icon"], iconify-icon') && !e.matches('input');

  // ---- role
  // A control's state is part of its role, so a disabled Save or the chosen chip isn't counted as
  // "another look" of the enabled or unchosen one.
  const stateOf = (e: Element, role: string) => {
    if (!/^(button|field|chip|tab|menu-item)/.test(role)) return '';
    if (e.matches(':disabled, [aria-disabled=true]')) return ' (disabled)';
    if (e.matches('[aria-pressed=true], [aria-selected=true], [aria-current]:not([aria-current=false]), [aria-checked=true]:not(input)')) return ' (chosen)';
    return '';
  };
  const roleOf = (e: Element): string | null => {
    if (e.matches(BUTTONISH) && isIconOnly(e)) return 'button-icon' + stateOf(e, 'button-icon');
    for (const [role, sel] of ROLE_RULES) if (e.matches(sel)) return role + stateOf(e, role);
    return null;
  };

  // ---- look
  const lookOf = (e: Element, role: string) => {
    const cs = getComputedStyle(e);
    const look: Record<string, string> = {
      color: colour(cs.color),
      background: cs.backgroundImage !== 'none' ? `${colour(cs.backgroundColor)} + image` : colour(cs.backgroundColor),
      'text-decoration': cs.textDecorationLine,
      'font-size': px(cs.fontSize),
      'font-weight': cs.fontWeight,
      'font-style': cs.fontStyle,
      'line-height': cs.lineHeight === 'normal' ? 'normal' : px(cs.lineHeight),
      padding: four(px(cs.paddingTop), px(cs.paddingRight), px(cs.paddingBottom), px(cs.paddingLeft)),
      radius: four(px(cs.borderTopLeftRadius), px(cs.borderTopRightRadius), px(cs.borderBottomRightRadius), px(cs.borderBottomLeftRadius)),
      border: (() => {
        const side = (w: string, s: string, c: string) => (s === 'none' || parseFloat(w) === 0 ? 'none' : `${px(w)} ${s} ${colour(c)}`);
        return four(
          side(cs.borderTopWidth, cs.borderTopStyle, cs.borderTopColor),
          side(cs.borderRightWidth, cs.borderRightStyle, cs.borderRightColor),
          side(cs.borderBottomWidth, cs.borderBottomStyle, cs.borderBottomColor),
          side(cs.borderLeftWidth, cs.borderLeftStyle, cs.borderLeftColor)
        );
      })(),
      font: cs.fontFamily.split(',')[0].replace(/["']/g, '').trim()
    };
    if (SIZE_ROLES.test(role)) look.height = px(String((e as HTMLElement).getBoundingClientRect().height));
    return look;
  };

  // ---- the background behind an element's text, composited down to the first opaque layer
  const behind = (e: Element): { bg: number[] | null; alt?: number[]; why?: string; fade: number } => {
    const layers: number[][] = [];
    let fade = 1;
    let opaque = false;
    // body and html are left to the base below: the dashboard background picture sits above them.
    for (let cur: Element | null = e; cur && cur !== document.body && cur !== document.documentElement; cur = cur.parentElement) {
      const cs = getComputedStyle(cur);
      const op = parseFloat(cs.opacity);
      if (op < 1) fade *= op;
      // A ::before/::after drawn as the element's surface (a tab's face) paints above its own background.
      const box = cur.getBoundingClientRect();
      const covers = (x: CSSStyleDeclaration) =>
        x.content !== 'none' && parseFloat(x.width) >= box.width * 0.9 && parseFloat(x.height) >= box.height * 0.9;
      // A surface drawn as a covering, absolutely placed sibling under the content: a tile's face
      // (.entry-bg) or a folder's shape (FolderShape). An SVG shape or a picture can't be read from
      // CSS (unmeasured); a plain fill is the layer at this level.
      let shapeLayer: number[] | null = null;
      for (const kid of Array.from(cur.children)) {
        if (kid.contains(e)) continue;
        const kcs = getComputedStyle(kid);
        if (!/absolute|fixed/.test(kcs.position) || kcs.visibility === 'hidden' || kcs.display === 'none') continue;
        const kb = kid.getBoundingClientRect();
        if (kb.width < box.width * 0.9 || kb.height < box.height * 0.9) continue;
        if (kid.matches('[data-folder-shape]') && kid.querySelector('svg')) return { bg: null, why: 'text over a drawn folder shape (SVG)', fade };
        if (kcs.backgroundImage !== 'none') return { bg: null, why: 'text over a picture or gradient', fade };
        const c = rgba(kcs.backgroundColor);
        if (c[3] > 0) shapeLayer = c[3] * parseFloat(kcs.opacity) >= 0.999 ? c : [c[0], c[1], c[2], c[3] * parseFloat(kcs.opacity)];
        // A folder's Rounded shape is a plain box whose colour (and any background of its own) is drawn by
        // its FolderSurface inside it, not on the shape: those covering layers, bottom first, are the surface.
        if (!shapeLayer && kid.matches('[data-folder-shape]')) {
          const inner: number[][] = [];
          for (const d of Array.from(kid.querySelectorAll('*'))) {
            const dcs = getComputedStyle(d);
            if (dcs.display === 'none' || dcs.visibility === 'hidden') continue;
            const db = d.getBoundingClientRect();
            if (db.width < kb.width * 0.9 || db.height < kb.height * 0.9) continue;
            if (dcs.backgroundImage !== 'none' || d.matches('img, video, canvas, svg')) return { bg: null, why: 'text over a picture or gradient', fade };
            const dc = rgba(dcs.backgroundColor);
            let op = 1;
            for (let a: Element | null = d; a && a !== kid; a = a.parentElement) op *= parseFloat(getComputedStyle(a).opacity);
            if (dc[3] * op > 0) inner.push([dc[0], dc[1], dc[2], dc[3] * op]);
          }
          // Composite the surface's layers (document order is paint order here) into one.
          if (inner.length) shapeLayer = inner.reduce((acc, l) => (l[3] >= 0.999 ? l : acc[3] === 0 ? l : overAlpha(l, acc)));
        }
      }
      if (shapeLayer) {
        layers.push(shapeLayer);
        if (shapeLayer[3] >= 0.999) break;
      }
      const surfaces = [getComputedStyle(cur, '::after'), getComputedStyle(cur, '::before'), cs].filter((x) => x === cs || covers(x));
      for (const sc of surfaces) {
        if (sc.backgroundImage && sc.backgroundImage !== 'none' && !/^none$/.test(sc.backgroundImage)) return { bg: null, why: 'text over a picture or gradient', fade };
        const c = rgba(sc.backgroundColor);
        if (c[3] > 0) {
          layers.push(c);
          if (c[3] >= 0.999) { opaque = true; break; }
        }
      }
      if (opaque) break;
    }
    // Anything still see-through sits on the page: the dashboard's background picture (if any) or white.
    let base = [255, 255, 255, 1];
    if (!layers.length || layers[layers.length - 1][3] < 0.999) {
      // The dashboard background (BackgroundLayer): a picture can't be measured; a plain colour can.
      const pic = Array.from(document.querySelectorAll('.background-root .background-layer')).find(
        (l) => visible(l) && getComputedStyle(l).backgroundImage !== 'none' && parseFloat(getComputedStyle(l).opacity) > 0
      );
      if (pic) {
        // Nearly opaque surfaces over the picture (a tile face at 95%): measure the worst case, the
        // surface over black and over white. Thinner ones can't be measured.
        const cover = 1 - layers.reduce((left, l) => left * (1 - l[3]), 1);
        if (cover < 0.85) return { bg: null, why: 'text over the dashboard background picture', fade };
        const onto = (b: number[]) => layers.reduceRight((acc, l) => (l[3] >= 0.999 ? l : over(l, acc)), b);
        return { bg: onto([0, 0, 0, 1]), alt: onto([255, 255, 255, 1]), fade };
      }
      const plain = Array.from(document.querySelectorAll('.background-root .background-color')).find(visible);
      const body = rgba(getComputedStyle(document.body).backgroundColor);
      const root = rgba(getComputedStyle(document.documentElement).backgroundColor);
      if (plain && rgba(getComputedStyle(plain).backgroundColor)[3] >= 0.999) base = rgba(getComputedStyle(plain).backgroundColor);
      else if (body[3] >= 0.999) base = body;
      else if (root[3] >= 0.999) base = root;
    }
    let bg = base;
    for (let i = layers.length - 1; i >= 0; i--) bg = layers[i][3] >= 0.999 ? layers[i] : over(layers[i], bg);
    return { bg, fade };
  };

  // ---- canvas text width (for selects and placeholders, which scrollWidth doesn't see)
  const textWidth = (text: string, cs: CSSStyleDeclaration) => {
    probe.font = `${cs.fontStyle} ${cs.fontWeight} ${cs.fontSize} ${cs.fontFamily}`;
    return probe.measureText(text).width;
  };

  // ---- the rulebook's expected values, resolved in this theme
  const expected: Record<string, Record<string, string>> = {};
  const undefinedTokens = new Set<string>();
  const host = document.createElement('div');
  host.style.cssText = 'position:absolute;left:-9999px;top:0;visibility:hidden';
  document.body.appendChild(host);
  const rootStyle = getComputedStyle(document.documentElement);
  const bodyStyle = getComputedStyle(document.body);
  for (const [role, props] of Object.entries(args.expect)) {
    expected[role] = {};
    for (const [prop, expr] of Object.entries(props)) {
      for (const m of expr.matchAll(/var\((--[\w-]+)\)/g)) {
        if (!rootStyle.getPropertyValue(m[1]).trim() && !bodyStyle.getPropertyValue(m[1]).trim()) undefinedTokens.add(m[1]);
      }
      const el = document.createElement('span');
      host.appendChild(el);
      const cssProp: Record<string, string> = {
        color: 'color', background: 'background-color', 'font-size': 'font-size', 'font-weight': 'font-weight',
        'font-style': 'font-style', 'text-decoration': 'text-decoration-line', radius: 'border-radius',
        padding: 'padding', 'border-color': 'border-color', font: 'font-family', 'line-height': 'line-height'
      };
      el.style.setProperty(cssProp[prop] ?? prop, expr);
      if (prop === 'border-color') el.style.borderStyle = 'solid';
      const cs = getComputedStyle(el);
      let v = '';
      if (prop === 'color') v = colour(cs.color);
      else if (prop === 'background') v = colour(cs.backgroundColor);
      else if (prop === 'border-color') v = colour(cs.borderTopColor);
      else if (prop === 'font-size') v = px(cs.fontSize);
      else if (prop === 'line-height') v = cs.lineHeight === 'normal' ? 'normal' : px(cs.lineHeight);
      else if (prop === 'radius') v = four(px(cs.borderTopLeftRadius), px(cs.borderTopRightRadius), px(cs.borderBottomRightRadius), px(cs.borderBottomLeftRadius));
      else if (prop === 'padding') v = four(px(cs.paddingTop), px(cs.paddingRight), px(cs.paddingBottom), px(cs.paddingLeft));
      else if (prop === 'font') v = cs.fontFamily.split(',')[0].replace(/["']/g, '').trim();
      else if (prop === 'text-decoration') v = cs.textDecorationLine;
      else v = cs.getPropertyValue(cssProp[prop] ?? prop);
      expected[role][prop] = v;
    }
  }
  host.remove();

  // ---- walk the scope
  let roots: Element[] = [document.body];
  let scopeFound = true;
  if (args.scope) {
    const all = Array.from(document.querySelectorAll(args.scope)).filter(visible);
    scopeFound = all.length > 0;
    // The topmost (last in the document) match: a dialog opened from a dialog is the one in front.
    roots = all.length ? [all[all.length - 1]] : [];
  }
  const result: CollectResult = {
    scopeFound,
    scopeSelector: args.scope ?? 'body',
    elements: [],
    clipped: [],
    contrast: [],
    contrastUnmeasured: [],
    contrastExempt: 0,
    iconButtons: [],
    iconButtonCount: 0,
    textCount: 0,
    expected,
    undefinedTokens: Array.from(undefinedTokens)
  };
  const seen = new Set<Element>();
  for (const root of roots) {
    const els = [root, ...Array.from(root.querySelectorAll('*'))];
    for (const e of els) {
      if (seen.has(e) || !visible(e)) continue;
      seen.add(e);
      if (e.closest('svg') && e.tagName.toLowerCase() !== 'svg') continue;
      if (e.closest('[data-census-skip]')) continue;
      const role = roleOf(e);
      const sel = selectorOf(e);
      const text = snippet(shownText(e) || e.getAttribute('aria-label') || e.getAttribute('placeholder') || '');
      if (role) result.elements.push({ role, sel, text, look: lookOf(e, role) });

      // icon-only buttons: an accessible name and a hover name
      if (role?.startsWith('button-icon')) {
        result.iconButtonCount++;
        const name = accName(e);
        const hover = (e.getAttribute('title') ?? '').trim() || (e.hasAttribute('data-hover-popup') ? '(its HOPS pop-up)' : '');
        const missing: string[] = [];
        if (!name) missing.push('accessible name');
        if (!hover) missing.push('hover name (title or a HOPS pop-up)');
        if (missing.length) result.iconButtons.push({ sel, accessibleName: name, hoverName: hover, missing });
      }

      // clipping
      if (role && CLIP_ROLES.test(role)) {
        const he = e as HTMLElement;
        const cs = getComputedStyle(e);
        const hasTitle = !!e.getAttribute('title') || shownByCard(e);
        if (e.matches('select')) {
          const s = e as HTMLSelectElement;
          const optText = s.selectedOptions[0]?.textContent?.trim() ?? '';
          const arrow = cs.appearance === 'none' ? 0 : 18;
          const room = he.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight) - arrow;
          const need = textWidth(optText, cs);
          if (optText && need > room + 1) result.clipped.push({ sel, role, text: snippet(optText), how: `select: text ${Math.round(need)}px in ${Math.round(room)}px`, hasTitle });
        } else if (e.matches('input, textarea')) {
          const i = e as HTMLInputElement;
          if (i.value && he.scrollWidth > he.clientWidth + 1 && e.matches('input')) {
            result.clipped.push({ sel, role, text: snippet(i.value), how: `value: ${he.scrollWidth}px in ${he.clientWidth}px`, hasTitle });
          } else if (!i.value && i.placeholder && !e.matches('[type=checkbox],[type=radio],[type=range]')) {
            const pcs = getComputedStyle(e, '::placeholder');
            const room = he.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight);
            if (e.matches('textarea') && !/^(pre|nowrap)$/.test(cs.whiteSpace) && e.getAttribute('wrap') !== 'off') {
              // A textarea wraps its placeholder over its rows: it is cut only when the wrapped lines are
              // taller than the box (measured laid out at the box's inner width, in the placeholder's font).
              const m = document.createElement('div');
              m.style.cssText = `position:absolute;left:-9999px;top:0;visibility:hidden;box-sizing:content-box;padding:0;border:0;width:${room}px;white-space:${cs.whiteSpace};overflow-wrap:${cs.overflowWrap};word-break:${cs.wordBreak};font:${pcs.fontStyle} ${pcs.fontWeight} ${pcs.fontSize} / ${cs.lineHeight} ${pcs.fontFamily};letter-spacing:${pcs.letterSpacing}`;
              m.textContent = i.placeholder;
              document.body.appendChild(m);
              const needH = m.getBoundingClientRect().height;
              m.remove();
              const roomH = he.clientHeight - parseFloat(cs.paddingTop) - parseFloat(cs.paddingBottom);
              if (needH > roomH + 1) result.clipped.push({ sel, role, text: snippet(i.placeholder), how: `placeholder: ${Math.round(needH)}px high in ${Math.round(roomH)}px`, hasTitle });
            } else {
              const need = textWidth(i.placeholder, pcs);
              if (need > room + 1) result.clipped.push({ sel, role, text: snippet(i.placeholder), how: `placeholder: ${Math.round(need)}px in ${Math.round(room)}px`, hasTitle });
            }
          }
        } else if (he.clientWidth > 0 && shownText(e)) {
          const ell = cs.textOverflow === 'ellipsis';
          if (he.scrollWidth > he.clientWidth + 1 && (cs.overflowX !== 'visible' || ell)) {
            result.clipped.push({ sel, role, text: snippet(shownText(e)), how: `${ell ? 'ellipsis' : 'cut'}: ${he.scrollWidth}px in ${he.clientWidth}px`, hasTitle });
          } else if (he.scrollHeight > he.clientHeight + 1 && cs.overflowY !== 'visible' && !/^(auto|scroll)$/.test(cs.overflowY)) {
            result.clipped.push({ sel, role, text: snippet(shownText(e)), how: `cut vertically: ${he.scrollHeight}px in ${he.clientHeight}px`, hasTitle });
          }
        }
      }
      // A truncated text anywhere (ellipsis), even outside the clip roles: the full text must be reachable.
      if (!(role && CLIP_ROLES.test(role))) {
        const he = e as HTMLElement;
        const cs = getComputedStyle(e);
        if (cs.textOverflow === 'ellipsis' && he.clientWidth > 0 && he.scrollWidth > he.clientWidth + 1 && shownText(e)) {
          result.clipped.push({ sel, role: role ?? 'text', text: snippet(shownText(e)), how: `ellipsis: ${he.scrollWidth}px in ${he.clientWidth}px`, hasTitle: hoverNamed(e) });
        } else if (cs.webkitLineClamp && cs.webkitLineClamp !== 'none' && he.clientHeight > 0 && he.scrollHeight > he.clientHeight + 1 && shownText(e)) {
          // Cut after its last allowed line (line-clamp, "…" at the end of the last line).
          result.clipped.push({ sel, role: role ?? 'text', text: snippet(shownText(e)), how: `ellipsis after ${cs.webkitLineClamp} lines: ${he.scrollHeight}px high in ${he.clientHeight}px`, hasTitle: hoverNamed(e) });
        }
      }

      // contrast: elements with their own text, and fields with a value or placeholder
      const isField = e.matches('input:not([type=checkbox]):not([type=radio]):not([type=range]):not([type=hidden]):not([type=color]), textarea, select');
      const own = isField ? ((e as HTMLInputElement).value || (e as HTMLInputElement).placeholder || '') : ownText(e);
      if (own && !e.closest('[aria-hidden=true]')) {
        result.textCount++;
        const cs = getComputedStyle(e);
        if (e.closest(':disabled, [aria-disabled=true], .disabled')) {
          result.contrastExempt++;
        } else {
          const placeholder = isField && !(e as HTMLInputElement).value;
          const fgCss = placeholder ? getComputedStyle(e, '::placeholder').color : cs.color;
          const fg0 = rgba(fgCss);
          const b = behind(e);
          if (fg0[3] === 0) {
            // transparent text (drawn some other way): nothing to measure
          } else if (!b.bg) {
            result.contrastUnmeasured.push({ sel, text: snippet(own), why: b.why ?? 'unknown' });
          } else {
            let bgUsed = b.bg;
            let fg = over([fg0[0], fg0[1], fg0[2], fg0[3] * b.fade], b.bg);
            let r = ratio(fg, b.bg);
            if (b.alt) {
              const fg2 = over([fg0[0], fg0[1], fg0[2], fg0[3] * b.fade], b.alt);
              const r2 = ratio(fg2, b.alt);
              if (r2 < r) [r, fg, bgUsed] = [r2, fg2, b.alt];
            }
            const size = parseFloat(cs.fontSize);
            const weight = parseInt(cs.fontWeight, 10) || 400;
            const large = size >= 24 || (size >= 18.66 && weight >= 700);
            const need = large ? 3 : 4.5;
            if (r < need - 0.005) {
              result.contrast.push({ sel, role: (role ?? 'text') + (placeholder ? ' (placeholder)' : '') + (b.alt ? ' (on a see-through surface over the background picture: worst case)' : ''), text: snippet(own), ratio: Math.round(r * 100) / 100, need, fg: hex(fg), bg: hex(bgUsed), size: px(cs.fontSize), weight: String(weight) });
            }
          }
        }
      }
    }
  }
  return result;
}
