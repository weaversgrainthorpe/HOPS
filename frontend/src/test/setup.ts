import '@testing-library/jest-dom/vitest';
import { afterEach } from 'vitest';
import { cleanup } from '@testing-library/svelte';
import { resetCanvasWidthForTests } from '#lib/layout/canvasWidth.ts';

// Reset DOM between tests so components from one test don't leak into the next
afterEach(() => {
	cleanup();
	// A tab canvas starts at the last drawn width: never one from another test.
	resetCanvasWidthForTests();
});

// Provide a stable matchMedia mock — components like the theme store call this
// at module init and jsdom doesn't ship matchMedia.
if (typeof window !== 'undefined' && !window.matchMedia) {
	window.matchMedia = (query: string) => ({
		matches: false,
		media: query,
		onchange: null,
		addListener: () => {},
		removeListener: () => {},
		addEventListener: () => {},
		removeEventListener: () => {},
		dispatchEvent: () => false
	});
}

// localStorage is provided by jsdom but reset between tests so persisted theme
// state etc. don't leak.
afterEach(() => {
	if (typeof localStorage !== 'undefined') {
		localStorage.clear();
	}
});

// Every dashboard a test puts into the config store is the wire form, or the test fails at once, naming the
// problem (configShapeCheck.ts): a fixture in an old or impossible shape can't make a test pass.
import { installConfigShapeCheck } from './configShapeCheck';
installConfigShapeCheck();
