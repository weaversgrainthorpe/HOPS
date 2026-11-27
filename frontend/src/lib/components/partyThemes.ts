/**
 * The party themes (the edit-mode logo easter egg, PartyTime.svelte). One list, the same shape for
 * every theme: PartyTime draws whichever one the party picked (stores/easterEggs.ts), with no
 * per-theme component.
 *
 * Pictures: frontend/static/party/<id>/, made by scripts/build-party-assets.py from the owner's
 * originals. Served by HOPS itself, never precached (swCache.precacheList): only an open party names
 * them, so nothing downloads until someone triple-clicks the logo, and only the chosen theme's.
 */

/**
 * Where one hop (or extra-layer picture) sits and how it moves: left / top in % of the screen (or
 * bottom, with fromBottom), size as a share of a base that scales with the screen, and its own
 * timing (seconds per movement, and a phase so no two are in step).
 *
 * A piece that crosses the screen (swim, convoy, drift) has its lane at y; x is 0 (its place comes
 * from the movement), dur is the seconds one crossing takes, and beat the seconds of its own
 * bob or bounce on the way.
 */
export interface PartyPlacement {
  x: number;
  y: number;
  s: number;
  dur: number;
  phase: number;
  fromBottom?: boolean;
  /**
   * Where it stands, left in % of the screen, when nothing moves (reduced motion, Animations Off), for
   * a piece whose place comes from its movement (a crossing starts off the screen edge).
   */
  stillX?: number;
  /** A crossing piece goes right to left, its picture mirrored (otherwise left to right). */
  back?: boolean;
  /** The seconds of a crossing piece's own bob or bounce as it goes. */
  beat?: number;
  /** In a convoy: how many pieces are ahead of this one in the line (0 leads). */
  behind?: number;
  /**
   * Beside the theme's keepClear area (the disco's mirror ball): on that side of it, with x in % of
   * the room between the screen edge (0) and the area (100), and y in % of the screen height.
   */
  side?: 'left' | 'right';
}

/**
 * A part of the backdrop picture no hop may cover, in fractions of the picture (0-1). Every backdrop
 * is BACKDROP_W x BACKDROP_H, drawn to cover the screen and centred (object-fit: cover).
 */
export interface PartyArea {
  x0: number;
  x1: number;
  y0: number;
  y1: number;
}

export const BACKDROP_W = 1672;
export const BACKDROP_H = 941;

/**
 * How a picture moves, on top of its own animation. Each is a CSS animation in PartyTime.svelte;
 * transforms only, and none flashes.
 *   none    still in place (the picture's own animation is enough)
 *   bob     hangs and swings, as the disco cones
 *   float   drifts slowly, as in no gravity
 *   swim    crosses the screen, rising and falling gently (back: right to left, mirrored)
 *   convoy  crosses the floor in a line, one after another, each hopping as it goes
 *   drift   crosses the screen slowly, bobbing and tipping as on waves
 *   sway    rocks from its base, as on a rolling deck
 *   hum     a tiny steady pulse, as a busy machine
 */
export type PartyMove = 'none' | 'bob' | 'float' | 'swim' | 'convoy' | 'drift' | 'sway' | 'hum';

/** The moves that cross the screen: the piece travels, and its picture bobs or hops on the way. */
export const CROSSING_MOVES: readonly PartyMove[] = ['swim', 'convoy', 'drift'];

export interface PartyPicture {
  /** The animation, and its first frame (shown for reduced motion or Animations Off). */
  anim: string;
  still: string;
  move: PartyMove;
}

export interface PartyTheme {
  id: 'disco' | 'space' | 'underwater' | 'server-room' | 'high-seas';
  /** The big line (the owner's taglines, verbatim). */
  tagline: string;
  /** The full-screen scene. If it fails, the party's dark overlay shows instead. */
  backdrop: string;
  bunny: PartyPicture & { alt: string; dur: number };
  hop: PartyPicture & { at: readonly PartyPlacement[] };
  /** A part of the backdrop the hops keep clear of; hops placed with side sit beside it. */
  keepClear?: PartyArea;
  /** A further layer between the backdrop and the hops (the underwater fronds). */
  extra?: PartyPicture & { at: readonly PartyPlacement[] };
  text: {
    /** The text's own dark band; every colour below is at least 7:1 on it (PartyTime.test.ts). */
    band: string;
    /** Exactly four: each letter cross-fades through them in turn (0.4 s fades, one a second). */
    colours: readonly [string, string, string, string];
    /** The tagline's CSS text-shadow: a glow, a metal edge, a rope edge. */
    shadow: string;
    /** Now and then one letter dims softly, like a status light (never with reduced motion). */
    flicker: boolean;
    /** The small "Escape to cancel" line, in one calm colour. */
    hint: string;
  };
}

const dir = (id: PartyTheme['id']) => `/party/${id}`;
const pictures = (id: PartyTheme['id'], name: 'bunny' | 'hop' | 'extra') => ({
  anim: `${dir(id)}/${name}.webp`,
  still: `${dir(id)}/${name}-still.webp`
});

export const PARTY_THEMES: readonly PartyTheme[] = [
  {
    id: 'disco',
    tagline: 'Party Time! They are playing our song: "At the HOP"',
    backdrop: `${dir('disco')}/backdrop.webp`,
    bunny: { ...pictures('disco', 'bunny'), move: 'none', alt: 'The HOPS bunny, dancing', dur: 0 },
    // The hop cones overhead in the top third, swinging either side of the mirror ball (the middle
    // fifth of the backdrop, its top 36 %), never over it, at any screen size (besideArea).
    keepClear: { x0: 0.4, x1: 0.6, y0: 0, y1: 0.36 },
    hop: {
      ...pictures('disco', 'hop'),
      move: 'bob',
      at: [
        { x: 6, y: 2, s: 0.78, dur: 3.4, phase: -0.3, side: 'left' },
        { x: 50, y: 28, s: 0.5, dur: 2.8, phase: -1.6, side: 'left' },
        { x: 94, y: 14, s: 0.95, dur: 3.8, phase: -0.9, side: 'left' },
        { x: 92, y: 3, s: 0.88, dur: 3.6, phase: -1.1, side: 'right' },
        { x: 48, y: 15, s: 0.6, dur: 3.1, phase: -2.2, side: 'right' },
        { x: 8, y: 27, s: 0.7, dur: 2.9, phase: -0.5, side: 'right' }
      ]
    },
    text: {
      band: '#0b0b18',
      colours: ['#ff5ad9', '#4df5ff', '#ffe14d', '#7dff6b'],
      shadow: '0 0 4px currentColor, 0 0 12px currentColor',
      flicker: false,
      hint: '#e6e6f5'
    }
  },
  {
    id: 'space',
    tagline: 'In space, no one can hear you HOP.',
    backdrop: `${dir('space')}/backdrop.webp`,
    // The astronaut drifts in low gravity; the hop aliens float about the sky.
    bunny: { ...pictures('space', 'bunny'), move: 'float', alt: 'The HOPS bunny, as an astronaut', dur: 5.5 },
    hop: {
      ...pictures('space', 'hop'),
      move: 'float',
      at: [
        { x: 9, y: 6, s: 1.12, dur: 7.2, phase: -1.1 },
        { x: 27, y: 24, s: 0.75, dur: 6.1, phase: -3.4 },
        { x: 73, y: 4, s: 1.35, dur: 8.3, phase: -2.0 },
        { x: 90, y: 26, s: 0.83, dur: 6.7, phase: -4.6 },
        { x: 52, y: 1, s: 0.68, dur: 7.8, phase: -5.3 }
      ]
    },
    text: {
      band: '#0a0d1a',
      // Two metals, clearly apart: silver-white and a cool cyan-steel. Each letter holds one for two
      // seconds, and the stagger makes the change sweep along the line like a slow sheen.
      colours: ['#f2f6fa', '#f2f6fa', '#5cc8e6', '#5cc8e6'],
      shadow: '0 1px 0 #2c3a4a, 0 -1px 0 rgba(255, 255, 255, 0.18), 0 0 8px rgba(92, 200, 230, 0.3)',
      flicker: false,
      hint: '#c4ccd6'
    }
  },
  {
    id: 'underwater',
    tagline: 'HOP in. The water’s lovely',
    backdrop: `${dir('underwater')}/backdrop.webp`,
    // The diver paddles in place; hop fish swim across both ways at their own speeds and depths;
    // fronds wave along the sea floor.
    bunny: { ...pictures('underwater', 'bunny'), move: 'float', alt: 'The HOPS bunny, diving', dur: 4.2 },
    hop: {
      ...pictures('underwater', 'hop'),
      move: 'swim',
      at: [
        { x: 0, y: 6, s: 0.91, dur: 19, phase: -2, beat: 3.2, stillX: 14 },
        { x: 0, y: 20, s: 0.65, dur: 15, phase: -9, beat: 2.6, back: true, stillX: 30 },
        { x: 0, y: 34, s: 0.78, dur: 22, phase: -15, beat: 3.6, stillX: 70 },
        { x: 0, y: 12, s: 0.59, dur: 17, phase: -12, beat: 2.8, back: true, stillX: 86 },
        { x: 0, y: 27, s: 0.5, dur: 25, phase: -5, beat: 3, back: true, stillX: 42 },
        { x: 0, y: 2, s: 0.7, dur: 21, phase: -18, beat: 3.4, stillX: 58 }
      ]
    },
    extra: {
      ...pictures('underwater', 'extra'),
      move: 'none',
      at: [
        { x: 4, y: -4, s: 1.3, dur: 0, phase: 0, fromBottom: true },
        { x: 15, y: -8, s: 1, dur: 0, phase: 0, fromBottom: true },
        { x: 27, y: -6, s: 0.8, dur: 0, phase: 0, fromBottom: true },
        { x: 73, y: -7, s: 0.85, dur: 0, phase: 0, fromBottom: true },
        { x: 85, y: -5, s: 1.1, dur: 0, phase: 0, fromBottom: true },
        { x: 96, y: -4, s: 1.3, dur: 0, phase: 0, fromBottom: true }
      ]
    },
    text: {
      band: '#04182a',
      // Aqua, aquamarine, sea-foam blue and teal.
      colours: ['#5ce1e6', '#7fffd4', '#9fdcff', '#4fd1c5'],
      shadow: '0 0 6px rgba(92, 225, 230, 0.35)',
      flicker: false,
      hint: '#cfe9f2'
    }
  },
  {
    id: 'server-room',
    tagline: 'Have you tried HOPping it off and on again?',
    backdrop: `${dir('server-room')}/backdrop.webp`,
    // The technician stands ready; a convoy of hop servers hops across the floor one after another,
    // and comes round again from the start after leaving.
    bunny: { ...pictures('server-room', 'bunny'), move: 'hum', alt: 'The HOPS bunny, as a technician', dur: 2.6 },
    hop: {
      ...pictures('server-room', 'hop'),
      move: 'convoy',
      at: [
        { x: 0, y: 1, s: 0.62, dur: 16, phase: -3, beat: 0.55, behind: 0, fromBottom: true, stillX: 12 },
        { x: 0, y: 1, s: 0.62, dur: 16, phase: -3, beat: 0.55, behind: 1, fromBottom: true, stillX: 26 },
        { x: 0, y: 1, s: 0.62, dur: 16, phase: -3, beat: 0.55, behind: 2, fromBottom: true, stillX: 74 },
        { x: 0, y: 1, s: 0.62, dur: 16, phase: -3, beat: 0.55, behind: 3, fromBottom: true, stillX: 88 }
      ]
    },
    text: {
      band: '#06120b',
      // Status-light green, mostly, and the cyan of the cables.
      colours: ['#39ff7a', '#39ff7a', '#4df5ff', '#39ff7a'],
      shadow: '0 0 3px currentColor, 0 0 9px rgba(57, 255, 122, 0.45)',
      flicker: true,
      hint: '#c9d1d9'
    }
  },
  {
    id: 'high-seas',
    tagline: 'All HOPS on deck!',
    backdrop: `${dir('high-seas')}/backdrop.webp`,
    // The pirate sways with the ship; hops in bottles drift across the sea, bobbing and tipping on
    // the waves: small and slow far out, just under the horizon, bigger and quicker close by.
    bunny: { ...pictures('high-seas', 'bunny'), move: 'sway', alt: 'The HOPS bunny, as a pirate', dur: 4.4 },
    hop: {
      ...pictures('high-seas', 'hop'),
      move: 'drift',
      at: [
        { x: 0, y: 41, s: 0.55, dur: 48, phase: -6, beat: 4.4, back: true, stillX: 24 },
        { x: 0, y: 43, s: 0.65, dur: 40, phase: -27, beat: 3.9, stillX: 78 },
        { x: 0, y: 46, s: 0.8, dur: 34, phase: -14, beat: 3.6, back: true, stillX: 38 },
        { x: 0, y: 3, s: 1.45, dur: 24, phase: -4, beat: 3.2, stillX: 10, fromBottom: true },
        { x: 0, y: 0, s: 1.25, dur: 28, phase: -19, beat: 3.4, back: true, stillX: 90, fromBottom: true }
      ]
    },
    text: {
      band: '#170e06',
      // Treasure gold, with a thin rope-brown edge.
      colours: ['#ffd34d', '#ffc83d', '#ffe38a', '#f5c542'],
      shadow: '-1px -1px 0 #8b5a2b, 1px -1px 0 #8b5a2b, -1px 1px 0 #8b5a2b, 1px 1px 0 #8b5a2b',
      flicker: false,
      hint: '#efe3c8'
    }
  }
];

/** Every picture a theme can name (for tests and the e2e). */
export function themePictures(t: PartyTheme): string[] {
  return [t.backdrop, t.bunny.anim, t.bunny.still, t.hop.anim, t.hop.still, ...(t.extra ? [t.extra.anim, t.extra.still] : [])];
}

/**
 * The geometry of hops placed beside a keepClear area (the disco cones either side of the mirror
 * ball). A cone swings +-7 degrees about its top and drops 12 % (the bob in PartyTime.svelte); with
 * that swing, what it draws reaches at most BESIDE_REACH of its width either side of its centre.
 */
export const BESIDE_REACH = 0.36;
/** Room kept between a piece placed beside the area and the area (px). */
export const BESIDE_GAP = 6;
/** Room kept between such a piece and the screen edge (px): little, so a phone's cones stay big enough to see. */
const BESIDE_EDGE = 2;
/** Narrower than this beside the area (px), a piece goes under it instead. */
const BESIDE_MIN_W = 28;

/** The pieces' base size (px): PartyTime.svelte's --piece-base, clamp(56px, 17vmin, 150px). */
export function pieceBase(vw: number, vh: number): number {
  return Math.min(150, Math.max(56, 0.17 * Math.min(vw, vh)));
}

/** Where an area of the backdrop is on a vw x vh screen (px): the backdrop covers it, centred. */
export function areaOnScreen(a: PartyArea, vw: number, vh: number) {
  const k = Math.max(vw / BACKDROP_W, vh / BACKDROP_H);
  const ox = (vw - BACKDROP_W * k) / 2;
  const oy = (vh - BACKDROP_H * k) / 2;
  return {
    left: ox + a.x0 * BACKDROP_W * k,
    right: ox + a.x1 * BACKDROP_W * k,
    top: oy + a.y0 * BACKDROP_H * k,
    bottom: oy + a.y1 * BACKDROP_H * k
  };
}

/**
 * A piece placed on one side of the area (p.side): its centre (left), its top and its width, in px.
 * It is made smaller if it would not fit in the room beside the area. On a screen so tall and narrow
 * that the area leaves no room beside it, the piece goes under the area, on its own side.
 */
export function besideArea(p: PartyPlacement, a: PartyArea, vw: number, vh: number): { left: number; top: number; width: number } {
  const r = areaOnScreen(a, vw, vh);
  const room = p.side === 'right' ? vw - r.right : r.left;
  const want = pieceBase(vw, vh) * p.s;
  const fit = (room - BESIDE_EDGE - BESIDE_GAP) / (2 * BESIDE_REACH);
  const under = fit < BESIDE_MIN_W;
  const span = under ? vw / 2 : room;
  const width = Math.min(want, (span - BESIDE_EDGE - BESIDE_GAP) / (2 * BESIDE_REACH));
  const spare = Math.max(0, span - BESIDE_EDGE - BESIDE_GAP - 2 * BESIDE_REACH * width);
  const fromEdge = BESIDE_EDGE + BESIDE_REACH * width + spare * (p.x / 100);
  const top = (p.y / 100) * vh + (under ? Math.max(0, r.bottom) + BESIDE_GAP : 0);
  return { left: p.side === 'right' ? vw - fromEdge : fromEdge, top, width };
}
