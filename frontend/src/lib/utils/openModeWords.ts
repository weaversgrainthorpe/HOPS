import type { OpenMode } from '#lib/generated/lists.ts';

/** The tile dialog's "When clicked, open" choices, in its order: the one place their words are. */
export const OPEN_MODE_WORDS: Record<OpenMode, string> = {
	newtab: 'In a new tab',
	sametab: 'In this tab',
	iframe: 'Inside HOPS (in a window over the dashboard)',
	popup: 'Ask each time (new tab or this tab)'
};

/** What a tile with no choice of its own does. */
export const DEFAULT_OPEN_MODE: OpenMode = 'newtab';
