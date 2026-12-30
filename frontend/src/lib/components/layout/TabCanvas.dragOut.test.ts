// Task 6 fix round 1 (M6): during a drag the tab is re-derived only when the dragged ids change — never on
// every frame (Tenet 4, 47cdeb4). Counts the calls of applyDragOut while a drag holding a folder open moves.
import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest';

vi.mock('#lib/utils/api.ts', async () => ({
  ...(await vi.importActual<object>('#lib/utils/api.ts')),
  saveDashboard: vi.fn(),
  getConfig: vi.fn(async () => { throw new Error('offline in tests'); })
}));
const calls = vi.hoisted(() => ({ n: 0 }));
vi.mock('#lib/stores/folderView.ts', async () => {
  const actual = await vi.importActual<typeof import('#lib/stores/folderView.ts')>('#lib/stores/folderView.ts');
  return {
    ...actual,
    applyDragOut: (...a: Parameters<typeof actual.applyDragOut>) => {
      calls.n++;
      return actual.applyDragOut(...a);
    }
  };
});

import { render } from '@testing-library/svelte';
import { tick } from 'svelte';
import TabCanvas from './TabCanvas.svelte';
import { dragSource, resetDragForTests, setActiveTab, setDragEnv } from '#lib/editor/drag/dragController.ts';
import { resetOpenInPlaceForTests, setDragOpens } from '#lib/stores/openInPlace.ts';
import { setLayout, resetEditor, startSession, draft, folder, tile, p, FakeRO } from '#lib/components/editor/editorTestKit.ts';

let frames: FrameRequestCallback[] = [];
const flush = () => {
  const f = frames;
  frames = [];
  f.forEach((cb) => cb(0));
};
const pe = (type: string, x: number, y: number) =>
  new PointerEvent(type, { clientX: x, clientY: y, bubbles: true, cancelable: true, pointerType: 'mouse', button: 0, pointerId: 1, isPrimary: true });

beforeEach(() => {
  vi.stubGlobal('ResizeObserver', FakeRO);
  resetEditor();
  resetOpenInPlaceForTests();
  resetDragForTests();
  setLayout([{ id: 'd1', name: 'Home', path: '/home', position: 0, revision: 1, adminOnly: false, display: { animatedFolderBackgrounds: false, animations: 'off', stickyBars: false }, icons: [], backgrounds: [], tabs: [{ id: 't1', name: 'Main', stopsStatusChecks: false, items: [
    folder('F', p(0, 0, 12, 8), [tile('k1'), folder('S', undefined, [tile('z')], { folder: { open: false } }), tile('k2')])
  ] }] }]);
  startSession();
  setActiveTab('t1');
  setDragEnv({
    hitTest: () => ({ container: null, dx: 0, dy: 0 }),
    raf: (cb) => { frames.push(cb); return frames.length; },
    cancelRaf: () => { frames = []; },
    measure: () => ({ left: 0, top: 0, width: 100, height: 100 }),
    viewport: () => ({ width: 2000, height: 2000 }),
    scrollBy: () => {}
  });
});
afterEach(() => {
  resetDragForTests();
  resetOpenInPlaceForTests();
  vi.unstubAllGlobals();
});

describe('TabCanvas during a drag (Tenet 4)', () => {
  it('a drag holding a folder open re-derives the tab when the dragged ids change, not on every frame', async () => {
    const d = draft();
    render(TabCanvas, { dashboard: d, tab: d.tabs[0], editing: true });
    await tick();
    const src = document.createElement('div');
    document.body.appendChild(src);
    const a = dragSource(src, { id: 'k2', enabled: true });
    src.dispatchEvent(pe('pointerdown', 10, 10));
    document.body.dispatchEvent(pe('pointermove', 20, 10));
    flush();
    setDragOpens('d1', [{ id: 'S', parent: 'F' }]);
    await tick();
    const after = calls.n;
    expect(after).toBeGreaterThan(0);
    for (let i = 0; i < 12; i++) {
      document.body.dispatchEvent(pe('pointermove', 30 + i * 7, 10 + i));
      flush();
      await tick();
    }
    expect(calls.n, 'twelve frames, the same dragged ids: no re-derivation').toBe(after);
    a.destroy?.();
  });
});
