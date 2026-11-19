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
   * a piece whose place comes from its movement (a swimmer's lane starts at the left edge).
   */
  stillX?: number;
}

/**
 * How a picture moves, on top of its own animation. Each is a CSS animation in PartyTime.svelte;
 * transforms only, and none flashes.
 *   none   still in place (the picture's own animation is enough)
 *   bob    hangs and swings, as the disco cones
 *   float  drifts slowly, as in no gravity
 *   swim   crosses the screen left to right with a gentle rise and fall
 *   sway   rocks from its base, as on a rolling deck
 *   rock   bobs and tips, as on waves
 *   hum    a tiny steady pulse, as a busy machine
 */
export type PartyMove = 'none' | 'bob' | 'float' | 'swim' | 'sway' | 'rock' | 'hum';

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
    tagline: 'Party Time!',
    backdrop: `${dir('disco')}/backdrop.webp`,
    bunny: { ...pictures('disco', 'bunny'), move: 'none', alt: 'The HOPS bunny, dancing', dur: 0 },
    // The hop cones overhead in the top third, swinging.
    hop: {
      ...pictures('disco', 'hop'),
      move: 'bob',
      at: [
        { x: 7, y: 3, s: 0.7, dur: 3.4, phase: -0.3 },
        { x: 21, y: 15, s: 0.45, dur: 2.8, phase: -1.6 },
        { x: 35, y: 2, s: 1, dur: 3.8, phase: -0.9 },
        { x: 50, y: 14, s: 0.55, dur: 3.1, phase: -2.2 },
        { x: 65, y: 1, s: 0.85, dur: 3.6, phase: -1.1 },
        { x: 79, y: 14, s: 0.5, dur: 2.9, phase: -0.5 },
        { x: 92, y: 4, s: 0.75, dur: 3.3, phase: -2.7 }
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
      // Chrome and brushed steel, with a cool blue sheen.
      colours: ['#e3e9f0', '#b9c6d6', '#d6dde6', '#a9c4e0'],
      shadow: '0 1px 0 #3a4352, 0 -1px 0 rgba(255, 255, 255, 0.18), 0 0 8px rgba(169, 196, 224, 0.25)',
      flicker: false,
      hint: '#c4ccd6'
    }
  },
  {
    id: 'underwater',
    tagline: 'Keep calm and carry prawn.',
    backdrop: `${dir('underwater')}/backdrop.webp`,
    // The diver paddles in place; hop fish swim across; fronds wave along the sea floor.
    bunny: { ...pictures('underwater', 'bunny'), move: 'float', alt: 'The HOPS bunny, diving', dur: 4.2 },
    hop: {
      ...pictures('underwater', 'hop'),
      move: 'swim',
      at: [
        { x: 0, y: 6, s: 0.91, dur: 19, phase: -2, stillX: 22 },
        { x: 0, y: 20, s: 0.65, dur: 15, phase: -9, stillX: 36 },
        { x: 0, y: 34, s: 0.78, dur: 22, phase: -15, stillX: 74 },
        { x: 0, y: 12, s: 0.59, dur: 17, phase: -12, stillX: 86 }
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
    tagline: 'Have you tried hopping it off and on again?',
    backdrop: `${dir('server-room')}/backdrop.webp`,
    // The technician stands ready; racks of hop servers hum on the floor either side.
    bunny: { ...pictures('server-room', 'bunny'), move: 'hum', alt: 'The HOPS bunny, as a technician', dur: 2.6 },
    hop: {
      ...pictures('server-room', 'hop'),
      move: 'hum',
      at: [
        { x: 9, y: 4, s: 1, dur: 2.4, phase: -0.4, fromBottom: true },
        { x: 25, y: 2, s: 0.7, dur: 2.9, phase: -1.5, fromBottom: true },
        { x: 75, y: 2, s: 0.7, dur: 2.7, phase: -0.9, fromBottom: true },
        { x: 91, y: 4, s: 1, dur: 2.5, phase: -2.1, fromBottom: true }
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
    tagline: 'All hops on deck!',
    backdrop: `${dir('high-seas')}/backdrop.webp`,
    // The pirate sways with the ship; hops in bottles bob and tip overhead, as on waves.
    bunny: { ...pictures('high-seas', 'bunny'), move: 'sway', alt: 'The HOPS bunny, as a pirate', dur: 4.4 },
    hop: {
      ...pictures('high-seas', 'hop'),
      move: 'rock',
      at: [
        { x: 8, y: 5, s: 1.05, dur: 3.6, phase: -0.8 },
        { x: 26, y: 16, s: 0.75, dur: 3.1, phase: -2.0 },
        { x: 50, y: 3, s: 0.9, dur: 4.0, phase: -1.3 },
        { x: 74, y: 15, s: 0.83, dur: 3.4, phase: -2.7 },
        { x: 92, y: 5, s: 1.12, dur: 3.8, phase: -0.2 }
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
