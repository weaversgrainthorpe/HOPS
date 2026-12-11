import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import BackgroundConfigModal from './BackgroundConfigModal.svelte';
import type { Background } from '$lib/types';
import { config } from '$lib/stores/config';
import { pictureRow, pictureUsage } from '../../../test/pictureListFixture';

// Phase 3.2b step 13: a background's pictures are pointers. A built-in by its key ('preset:<file>'); one of yours
// (`pic`) has its entry held with a stored dashboard, which the picker draws from.
const pointers = new Map<string, string>();
const syncPics = () =>
  config.set({ dashboards: [{ id: 'bg', name: 'D', path: '/bg', position: 0, revision: 1, adminOnly: false, tabs: [], backgrounds: [...pointers].map(([a, ref]) => ({ ref, address: a, name: a.split('/').pop() })) }] } as never);
function pic(address: string): string {
  if (!pointers.has(address)) pointers.set(address, `yours:${pointers.size + 1}`);
  syncPics();
  return pointers.get(address)!;
}

// One picker at every level, over the server's one list (rework 3.4). The fake server holds HOPS's built-in
// backgrounds (the generated presets, as the server's catalogue has them) and `yours`; its search is the name, as
// the server's is; `fail` makes the read fail.
const server = vi.hoisted(() => ({ yours: [] as import('$lib/generated/wire').PictureRow[], fail: null as Error | null }));
const confirmMock = vi.hoisted(() => vi.fn());
vi.mock('$lib/stores/confirmModal', async (orig) => ({ ...(await orig<object>()), confirm: (...a: unknown[]) => confirmMock(...a) }));

vi.mock('$lib/utils/api', async (orig) => {
  const f = await import('../../../test/pictureListFixture');
  const { BACKGROUND_PRESETS } = await import('$lib/generated/backgrounds');
  const builtIns = BACKGROUND_PRESETS.map((p) => {
    const ref = `preset:${p.url.split('/').pop()}`;
    return f.pictureRow(ref, p.name, { source: 'presets', category: p.category, categoryName: p.category, entry: { ref, address: p.url } });
  });
  return {
    ...(await orig<object>()),
    getPictureList: vi.fn(async (_kind: string, ask: { q?: string; source?: string } = {}) => {
      if (server.fail) throw server.fail;
      const q = (ask.q ?? '').toLowerCase();
      const rows = [...(ask.source === 'yours' ? [] : builtIns), ...server.yours].filter((r) => r.name.toLowerCase().includes(q));
      return f.pictureList(rows);
    }),
    getPictureUsage: vi.fn().mockResolvedValue(f.pictureUsage()),
    uploadPicture: vi.fn(),
    deletePicture: vi.fn()
  };
});

beforeEach(() => {
  syncPics();
  server.yours = [];
  server.fail = null;
});

/** One of yours on the fake server, as its list row. */
const mine = (id: number, name: string) =>
  pictureRow(`yours:${id}`, name, { entry: { ref: `yours:${id}`, name, address: `/pictures/${id}.jpg` }, category: 'uploaded', categoryName: 'Uploads' });

type Level = 'dashboard' | 'tab' | 'folder';
/** Slideshows animate here: every control the level has is shown. */
const MOVING = { folderAnimationsOn: true, reducedMotion: false };
function open(level: Level, background?: Background) {
  const onSave = vi.fn();
  const onCancel = vi.fn();
  render(BackgroundConfigModal, { runtime: MOVING, level, background, onSave, onCancel });
  return { onSave, onCancel };
}
/** Choose on a background's row in the background list (Settings › Backgrounds' own list, in choose mode). */
const choose = async (name: string) => {
  await fireEvent.input(await screen.findByRole('searchbox', { name: 'Search' }), { target: { value: name } });
  await fireEvent.click(await screen.findByRole('button', { name: `Choose ${name}` }));
};
/** The Save button in `root`, as the admin can reach it. Finding it by role skips the per-element hidden-style check
 * (`hidden: true`), which dominated these cases' time over the modal's large list (review 3.6c list r2, N6); so
 * toBeVisible keeps that the admin can see it, and the closest() check keeps what that skipped lookup also refused: a
 * button inside an aria-hidden or inert container (review 3.6c list r3, P2). */
const reachableSave = (root: HTMLElement) => {
  const button = within(root).getByRole('button', { name: 'Save', hidden: true });
  expect(button).toBeVisible();
  expect(button.closest('[aria-hidden="true"],[inert]')).toBeNull();
  return button;
};
/** Save in the dialog's own footer. */
const save = () => fireEvent.click(reachableSave(screen.getByRole('dialog', { name: /background$/i })));
// Plain wording per level: the dashboard has an on/off checkbox "Show background"
// (on = not inherit); tab and folder have a two-choice radio group.
const sameOption = () => screen.getByRole('radio', { name: /^Same as / }) as HTMLInputElement;
const ownOption = () => screen.getByRole('radio', { name: 'Its own background' }) as HTMLInputElement;
const showSwitch = () => screen.getByRole('checkbox', { name: 'Show background' }) as HTMLInputElement;
// Folder level: backgrounds only — "No background of its own — show what's behind" / "Its own background".
const behindOption = () => screen.getByRole('radio', { name: "No background of its own — show what's behind" }) as HTMLInputElement;
const pictureOption = () => screen.getByRole('radio', { name: 'Its own background' }) as HTMLInputElement;
/** Is "inherit" currently on, whichever control this level has? */
function inheritIsOn(level: Level): boolean {
  return level === 'dashboard' ? !showSwitch().checked : level === 'folder' ? behindOption().checked : sameOption().checked;
}
/** Click the control that turns inherit on (to = true) or off. */
async function setInherit(level: Level, to: boolean) {
  if (level === 'dashboard') {
    if (showSwitch().checked === to) await fireEvent.click(showSwitch());
  } else if (level === 'folder') {
    await fireEvent.click(to ? behindOption() : pictureOption());
  } else {
    await fireEvent.click(to ? sameOption() : ownOption());
  }
}

describe('BackgroundConfigModal at every level', () => {
  it('has a title per level', () => {
    for (const [level, title] of [['dashboard', 'Dashboard background'], ['tab', 'Tab background'], ['folder', 'Folder background']] as const) {
      const { unmount } = render(BackgroundConfigModal, { runtime: MOVING, level, onSave: vi.fn(), onCancel: vi.fn() });
      expect(screen.getByRole('heading', { level: 2 }).textContent).toMatch(new RegExp(title, 'i'));
      unmount();
    }
  });

  it('has no per-tab toggle any more', () => {
    open('dashboard', { kind: 'picture', picture: 'preset:network-grid.jpg' });
    expect(screen.queryByText(/Individual backgrounds per tab/i)).toBeNull();
  });

  it('folder level hides the overlay darkness and blur; tab level shows them', () => {
    const bg: Background = { kind: 'picture', picture: 'preset:network-grid.jpg' };
    const { unmount } = render(BackgroundConfigModal, { runtime: MOVING, level: 'folder', background: bg, onSave: vi.fn(), onCancel: vi.fn() });
    expect(screen.queryByText(/Overlay darkness/i)).toBeNull();
    expect(screen.queryByText(/Overlay blur/i)).toBeNull();
    unmount();
    open('tab', bg);
    expect(screen.getByText(/Overlay darkness/i)).toBeInTheDocument();
    expect(screen.getByText(/Overlay blur/i)).toBeInTheDocument();
  });

  it('folder level never writes overlay fields (a background picked there has none)', async () => {
    const { onSave } = open('folder');
    await fireEvent.click(pictureOption());
    await fireEvent.click(screen.getByRole('button', { name: /^Image$/ }));
    await choose('Dark server racks');
    await save();
    const out = onSave.mock.calls[0][0] as Background;
    expect(out).toMatchObject({ kind: 'picture', picture: 'preset:network-grid.jpg' });
    expect(out).not.toHaveProperty('overlayOpacity');
    expect(out).not.toHaveProperty('overlayBlur');
  });

  it('choosing a background marks exactly one row Chosen, and the list is the shared one (PreviewThumb, no hover preview)', async () => {
    open('dashboard', { kind: 'picture', picture: 'preset:dark-gradient.jpg' });
    await choose('Dark server racks');
    const chosen = document.querySelectorAll('[data-picture-list] [data-chosen]');
    expect(chosen).toHaveLength(1);
    expect(chosen[0].getAttribute('data-picture-ref')).toBe('preset:network-grid.jpg');
    expect(chosen[0].textContent).toContain('Chosen');
    // The row draws the preset with this build's version (presetUrl); the stored value stays plain.
    expect(chosen[0].querySelector('img[src="/presets/network-grid.jpg?v=testpresets"]')).not.toBeNull();
    expect(within(chosen[0] as HTMLElement).getByRole('button', { name: /^Preview / })).toBeTruthy();
    expect(document.querySelector('.hover-preview')).toBeNull();
    // The chosen background is named above the list.
    expect(document.querySelector('[data-chosen-picture]')?.textContent).toContain('Dark server racks');
  });

  it('a slideshow: Add to slideshow and Remove from slideshow on each row', async () => {
    const { onSave } = open('tab', { kind: 'slideshow', images: ['preset:dark-gradient.jpg'] });
    await fireEvent.input(await screen.findByRole('searchbox', { name: 'Search' }), { target: { value: 'Dark server racks' } });
    await fireEvent.click(await screen.findByRole('button', { name: 'Add Dark server racks to the slideshow' }));
    await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'Teal to navy' } });
    await fireEvent.click(await screen.findByRole('button', { name: 'Remove Teal to navy from the slideshow' }));
    await save();
    expect((onSave.mock.calls[0][0] as Background).images).toEqual(['preset:network-grid.jpg']);
  });

  describe('plain on/off wording per level', () => {
    const pic: Background = { kind: 'picture', picture: 'preset:network-grid.jpg' };

    it('dashboard: a labelled checkbox "Show background" with the On/Off word, on by default', () => {
      open('dashboard', pic);
      expect(showSwitch().checked).toBe(true);
      expect(showSwitch().closest('label')?.textContent?.trim()).toBe('On');
      expect(screen.queryByRole('switch')).toBeNull();
      expect(screen.getByText('Shown behind the whole dashboard.')).toBeInTheDocument();
      expect(screen.queryByText(/keep this background stored/i)).toBeNull();
    });
    // Phase 3.2b step 13: no inherit form, so nothing is kept while it is off; a background it had is said to go.
    it('dashboard off: no background, and a background it had is said to go when saved', async () => {
      open('dashboard', pic);
      await fireEvent.click(showSwitch());
      expect(showSwitch().checked).toBe(false);
      expect(showSwitch().closest('label')?.textContent?.trim()).toBe('Off');
      expect(screen.getByText('No background.')).toBeInTheDocument();
      expect(screen.getByText("The dashboard's background is removed when you save.")).toBeInTheDocument();
      expect(screen.queryByText(/kept/i)).toBeNull();
    });
    it('dashboard with none opens Off and says nothing is removed', () => {
      open('dashboard');
      expect(showSwitch().checked).toBe(false);
      expect(screen.queryByText(/removed when you save/)).toBeNull();
    });
    it('tab: a radio group, "Same as the dashboard" / "Its own background"', () => {
      open('tab', pic);
      const group = screen.getByRole('radiogroup', { name: /tab background/i });
      expect(group).toBeInTheDocument();
      expect(sameOption().labels?.[0].textContent?.trim()).toBe('Same as the dashboard');
      expect(ownOption().checked).toBe(true);
      expect(screen.queryByRole('checkbox', { name: 'Show background' })).toBeNull();
    });
    it('tab same-as: its own background is said to go when saved', async () => {
      open('tab', pic);
      await fireEvent.click(sameOption());
      expect(sameOption().checked).toBe(true);
      expect(screen.getByText("This tab's own background is removed when you save.")).toBeInTheDocument();
      // Nothing is kept, so its controls are gone while it shows the dashboard's.
      expect(screen.queryByRole('button', { name: /^Image$/ })).toBeNull();
    });
    it('folder: "No background of its own — show what\'s behind" / "Its own background"', async () => {
      open('folder', pic);
      expect(screen.getByRole('radiogroup', { name: /folder background/i })).toBeInTheDocument();
      expect(pictureOption().checked).toBe(true);
      await fireEvent.click(behindOption());
      expect(behindOption().checked).toBe(true);
      expect(screen.queryByRole('radio', { name: /^Same as / })).toBeNull();
      expect(screen.getByText("This folder's own background is removed when you save.")).toBeInTheDocument();
    });
    it('folder with no background starts on "No background of its own"', () => {
      open('folder');
      expect(behindOption().checked).toBe(true);
    });
    it('no level, in either state, says "uses the background below"', () => {
      for (const level of ['dashboard', 'tab', 'folder'] as const) {
        for (const bg of [pic, undefined]) {
          const { unmount } = render(BackgroundConfigModal, { runtime: MOVING, level, background: bg, onSave: vi.fn(), onCancel: vi.fn() });
          expect(document.body.textContent).not.toMatch(/uses the background below/i);
          unmount();
        }
      }
    });
    it('choosing what\'s behind saves no background of its own (absent)', async () => {
      const { onSave } = open('folder', { ...pic, opacity: 0.4 });
      await fireEvent.click(behindOption());
      await save();
      expect(onSave).toHaveBeenCalledWith(undefined, []);
    });
  });

  describe('exact round trip', () => {
    const cases: [Level, Background][] = [
      ['dashboard', { kind: 'slideshow', images: ['preset:network-grid.jpg'], interval: 40, transition: 'kenburns', transitionDuration: 2, overlayOpacity: 0.4, overlayBlur: 3 }],
      ['tab', { kind: 'picture', picture: pic('/backgrounds/a.jpg') }],
      ['folder', { kind: 'colour', color: '#123456', opacity: 0.3 }],
      ['folder', { kind: 'picture', picture: 'preset:network-grid.jpg', overlayOpacity: 0.3, fit: 'contain' }],
      ['tab', { kind: 'slideshow', images: [pic('/backgrounds/a.jpg')], picture: pic('/backgrounds/old.jpg') }],
      ['folder', { kind: 'picture', picture: pic('/backgrounds/a.jpg'), future: { x: 1 } } as unknown as Background]
    ];
    for (const [level, bg] of cases) {
      it(`a no-op open + Save gives back an equal background (${level}: ${JSON.stringify(bg)})`, async () => {
        const { onSave } = open(level, structuredClone(bg));
        await save();
        expect(onSave).toHaveBeenCalledTimes(1);
        expect(onSave.mock.calls[0][0]).toEqual(bg);
      });
    }

    it('an unknown key survives a no-op Save', async () => {
      const bg = { kind: 'picture', picture: pic('/backgrounds/a.jpg'), future: 'kept' } as unknown as Background;
      const r = open('tab', structuredClone(bg));
      await save();
      expect(r.onSave.mock.calls[0][0]).toEqual(bg);
    });

    it('a slideshow keeps a stored value, and changing one field writes only that field', async () => {
      const bg: Background = { kind: 'slideshow', images: ['preset:network-grid.jpg'], picture: 'preset:old.jpg' };
      const { onSave } = open('folder', structuredClone(bg));
      await fireEvent.input(screen.getByLabelText(/^Background opacity/), { target: { value: '50' } });
      await save();
      expect(onSave.mock.calls[0][0]).toEqual({ ...bg, opacity: 0.5 });
    });

    it('an unsafe saved slideshow image is reported inline and blocks Save (never re-saved silently)', async () => {
      // A picture of yours whose file is gone: its entry has no address.
      const { onSave } = open('tab', { kind: 'slideshow', images: ['preset:network-grid.jpg', 'yours:404'] });
      const alerts = () => screen.getAllByRole('alert').map((a) => a.textContent ?? '');
      // Said as missing, in plain words, never by its pointer (review 3 #4).
      expect(alerts().some((t) => t.includes('1 background in this slideshow is no longer in HOPS. Remove it with × to save.'))).toBe(true);
      expect(alerts().join(' ')).not.toContain('yours:404');
      await save();
      expect(onSave).not.toHaveBeenCalled();
      expect(alerts().some((t) => /remove it to save/i.test(t))).toBe(true);
    });
  });

  it('choosing the dashboard\'s at the tab level saves no background of its own, whatever it had', async () => {
    const images = ['preset:network-grid.jpg', 'preset:data-center.jpg'];
    const { onSave } = open('tab', { kind: 'slideshow', images, interval: 40 });
    expect(inheritIsOn('tab')).toBe(false);
    await setInherit('tab', true);
    expect(screen.getByText(/own background is removed when you save/i)).toBeInTheDocument();
    await save();
    expect(onSave).toHaveBeenCalledWith(undefined, []);
  });

  it('no background of its own opens on the parent\'s, and Save keeps it absent', async () => {
    for (const level of ['dashboard', 'tab', 'folder'] as const) {
      const { onSave } = open(level);
      expect(inheritIsOn(level)).toBe(true);
      await save();
      expect(onSave).toHaveBeenCalledWith(undefined, []);
      document.body.innerHTML = '';
    }
  });

  it('turning it on starts a background of its own', async () => {
    const { onSave } = open('dashboard');
    await setInherit('dashboard', false);
    await fireEvent.click(screen.getByRole('button', { name: /^Colour$/ }));
    await save();
    // A colour has no fit (review 3 #2): none is written, so the server has nothing to leave out.
    expect(onSave.mock.calls[0][0]).toEqual({ kind: 'colour', color: '#1e293b' });
  });

  it('a picture at Cover (the default) is saved with no fit; Contain is written (decision 5)', async () => {
    let r = open('dashboard');
    await setInherit('dashboard', false);
    await fireEvent.click(screen.getByRole('button', { name: /^Image$/ }));
    await choose('Dark server racks');
    await save();
    expect(r.onSave.mock.calls[0][0]).toEqual({ kind: 'picture', picture: 'preset:network-grid.jpg' });
    // The picked picture's entry is handed to the host with the background (the host adds it to the draft when it
    // applies the background; never at the pick, so a Cancel changes nothing).
    expect(r.onSave.mock.calls[0][1]).toEqual([{ ref: 'preset:network-grid.jpg', address: '/presets/network-grid.jpg' }]);
    document.body.innerHTML = '';
    r = open('tab', { kind: 'picture', picture: 'preset:network-grid.jpg', fit: 'contain' });
    await fireEvent.click(screen.getByRole('button', { name: /^Cover/ }));
    await save();
    expect(r.onSave.mock.calls[0][0]).toEqual({ kind: 'picture', picture: 'preset:network-grid.jpg' });
  });

  it('one opacity slider (the shared OpacitySlider, in %) writes background.opacity (0–1)', async () => {
    const { onSave } = open('folder', { kind: 'picture', picture: 'preset:network-grid.jpg' });
    const slider = screen.getByLabelText(/^Background opacity/) as HTMLInputElement;
    expect(slider.type).toBe('range');
    expect(slider.min).toBe('0');
    expect(slider.max).toBe('100');
    expect(slider.value).toBe('100');
    await fireEvent.input(slider, { target: { value: '50' } });
    await save();
    expect((onSave.mock.calls[0][0] as Background).opacity).toBe(0.5);
  });

  it('a stored out-of-range opacity is clamped', async () => {
    const { onSave } = open('tab', { kind: 'colour', color: '#112233', opacity: 7 });
    await save();
    expect((onSave.mock.calls[0][0] as Background).opacity).toBe(1);
  });

  it('a Colour background uses the shared swatch picker (no "none" swatch: a colour is needed)', async () => {
    const { onSave } = open('tab', { kind: 'colour', color: '#ef4444' });
    expect(document.querySelector('input[type="color"]:not(.custom-picker-input)')).toBeNull();
    expect(screen.getByRole('button', { name: 'Red' }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.queryByRole('button', { name: 'None (use theme default)' })).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Blue' }));
    await save();
    expect((onSave.mock.calls[0][0] as Background).color).toBe('#3b82f6');
  });

  it('a stored colour that is not a swatch keeps a swatch of its own: shown, picked again after another, never changed silently', async () => {
    const { onSave } = open('tab', { kind: 'colour', color: '#123457' });
    const kept = screen.getByRole('button', { name: 'Your colour' });
    expect(kept.getAttribute('aria-pressed')).toBe('true');
    await fireEvent.click(screen.getByRole('button', { name: 'Red' }));
    expect(screen.getByRole('button', { name: 'Your colour' }).getAttribute('aria-pressed')).toBe('false');
    await fireEvent.click(screen.getByRole('button', { name: 'Your colour' }));
    await save();
    expect((onSave.mock.calls[0][0] as Background).color).toBe('#123457');
  });

  it('a stored free-text colour (not hex) is shown and kept as it is', async () => {
    const { onSave } = open('tab', { kind: 'colour', color: 'rebeccapurple' });
    expect(screen.getByRole('button', { name: 'Your colour' }).getAttribute('aria-pressed')).toBe('true');
    await save();
    expect((onSave.mock.calls[0][0] as Background).color).toBe('rebeccapurple');
  });

  it('a stored colour the browser cannot draw gets a "?" swatch, still selected, and is saved back as it is', async () => {
    vi.stubGlobal('CSS', { supports: (_p: string, v: string) => v !== 'not-a-colour' });
    try {
      const { onSave } = open('tab', { kind: 'colour', color: 'not-a-colour' });
      const kept = screen.getByRole('button', { name: "Your colour (it can't be shown)" });
      expect(kept.getAttribute('aria-pressed')).toBe('true');
      expect(kept.classList.contains('unknown')).toBe(true);
      expect(kept.textContent?.trim()).toBe('?');
      await save();
      expect((onSave.mock.calls[0][0] as Background).color).toBe('not-a-colour');
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('a colour background gets the opacity slider too (dashboard and tab levels)', () => {
    open('tab', { kind: 'colour', color: '#112233' });
    expect(screen.getByLabelText(/^Background opacity/)).toBeInTheDocument();
  });

  // Rework 3.4 (the "until phase 3.4" refusal goes): an upload made in the picker is used, by its pointer
  // (yours:<id>): every uploaded background joins the slideshow, and its entry is held for drawing.
  it('every upload made in a slideshow picker joins it, by its pointer; the slideshow keeps what it had', async () => {
    const api = await import('$lib/utils/api');
    const added = (id: number) => {
      server.yours.push(mine(id, `u${id}`));
      return { entry: { ref: `yours:${id}`, name: `u${id}`, address: `/pictures/${id}.jpg` }, reused: false };
    };
    vi.mocked(api.uploadPicture).mockImplementationOnce(async () => added(41)).mockImplementationOnce(async () => added(42));
    const { onSave } = open('tab', { kind: 'slideshow', images: ['preset:network-grid.jpg'] });
    const input = await screen.findByLabelText('Choose backgrounds to upload');
    const files = ['u1.jpg', 'u2.jpg'].map((n) => new File([new Uint8Array([255, 216, 255])], n, { type: 'image/jpeg' }));
    Object.defineProperty(input, 'files', { value: files, configurable: true });
    await fireEvent.change(input);
    await waitFor(() => expect(document.querySelectorAll('.selected-image')).toHaveLength(3));
    expect(api.uploadPicture).toHaveBeenCalledWith('background', files[0], { tileName: '' });
    expect(screen.queryByTestId('background-pick-refusal')).toBeNull();
    await save();
    expect((onSave.mock.calls[0][0] as Background).images).toEqual(['preset:network-grid.jpg', 'yours:41', 'yours:42']);
  });

  // Task 195: a picture at another site is never loaded, even were its entry to name one (the server sends only
  // HOPS's own addresses).
  it('a picture whose entry is at another site is never loaded, and there is no Retry', async () => {
    open('tab', { kind: 'slideshow', images: [pic('https://img.example.invalid/photo.jpg'), 'preset:network-grid.jpg'] });
    await waitFor(() => expect(document.querySelectorAll('.selected-image')).toHaveLength(2));
    expect(document.body.innerHTML).not.toMatch(/src="https?:/);
    expect(document.body.innerHTML).not.toMatch(/url\(&quot;https?:|url\("https?:/);
    expect(screen.queryByRole('button', { name: 'Retry' })).toBeNull();
  });

  // Phase 3.4: backgrounds of yours can be chosen again (an upload, From address), so the words no longer send the
  // admin to the built-in ones only.
  // Review M1 (owner, 2026-11-21, Task 112): a chosen built-in this HOPS doesn't have is named in the background
  // screens' word on the Chosen line.
  it('a chosen background HOPS no longer has is named "a background that is no longer in HOPS"', () => {
    open('tab', { kind: 'picture', picture: 'preset:no-such-background.jpg' });
    expect(document.querySelector('[data-chosen-picture] .chosen-name')?.textContent).toBe('a background that is no longer in HOPS');
  });

  it("a stored single background HOPS can't draw blocks Save, said as missing, with where to choose another", async () => {
    const { onSave } = open('tab', { kind: 'picture', picture: 'yours:404' });
    await save();
    expect(onSave).not.toHaveBeenCalled();
    const said = screen.getAllByRole('alert').map((a) => a.textContent ?? '');
    expect(said).toContain('This background is no longer in HOPS. Choose another below.');
    expect(said.join(' ')).not.toMatch(/yours:|built-in one/i);
  });

  it('an empty slideshow is refused visibly', async () => {
    const { onSave } = open('folder', { kind: 'slideshow', images: [] });
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toBe('A slideshow needs at least 1 background: add one, or choose another kind.');
  });

  it('a slideshow says background, the background screens\' word (owner, 2026-11-21), in its list and its limit', async () => {
    const { onSave } = open('folder', { kind: 'slideshow', images: Array.from({ length: 201 }, () => 'preset:network-grid.jpg') });
    expect(screen.getByText('Selected backgrounds (201)')).toBeTruthy();
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getAllByRole('alert').map((a) => a.textContent)).toContain('A slideshow can have at most 200 backgrounds.');
  });

  it('None saves no background (tab level)', async () => {
    const { onSave } = open('tab', { kind: 'picture', picture: 'preset:network-grid.jpg' });
    await fireEvent.click(screen.getByRole('button', { name: /^None$/ }));
    await save();
    expect(onSave).toHaveBeenCalledWith(undefined, []);
  });

  it('a failed list load is visible, with its reason and Retry', async () => {
    server.fail = new Error('HTTP 500');
    open('tab', { kind: 'picture', picture: 'preset:network-grid.jpg' });
    // The shared load-error look: what failed, why, what is shown instead, and Retry.
    const alert = await waitFor(() => {
      const el = document.querySelector('[data-load-error]');
      expect(el).not.toBeNull();
      return el as HTMLElement;
    });
    // The whole list is the server's (rework 3.4): nothing is shown in its place, and nothing claims otherwise.
    expect(alert).toHaveTextContent("Couldn't load the backgrounds: HTTP 500.");
    expect(alert.textContent).not.toMatch(/are shown/);
    expect(alert.querySelector('button[data-action="retry"]')).not.toBeNull();
  });

  describe('slideshow timing is bounded', () => {
    const imgs = ['preset:network-grid.jpg', 'preset:dark-gradient.jpg'];
    const interval = () => screen.getByLabelText(/^Rotation interval/) as HTMLInputElement;
    const duration = () => screen.getByLabelText(/^Transition duration/) as HTMLInputElement;

    it('the inputs carry the bounds', () => {
      open('tab', { kind: 'slideshow', images: imgs });
      // The interval says its range in its hint (AmountField: text, refused out of range).
      expect(screen.getByText('How long each background shows, from 5 to 3,600 seconds.')).toBeInTheDocument();
      expect(duration().min).toBe('0.5');
      expect(duration().max).toBe('5');
    });

    it("a stored timing that isn't a number is said as unusable, never as too fast or too slow (fix round 1, M1)", () => {
      open('tab', { kind: 'slideshow', images: imgs, interval: 'abc' as unknown as number, transitionDuration: 0 });
      expect(screen.getByText(/saved interval isn't a number HOPS can use, so it now changes every \d+ seconds\. Save to keep that\./)).toBeInTheDocument();
      expect(screen.getByText(/saved transition time isn't a number HOPS can use, so it now takes [\d.]+ seconds\. Save to keep that\./)).toBeInTheDocument();
      expect(screen.queryByText(/than HOPS allows/)).toBeNull();
    });

    it('a stored out-of-range value is shown clamped, says so, and is saved clamped (never refused)', async () => {
      const { onSave } = open('tab', { kind: 'slideshow', images: imgs, interval: 0.1, transitionDuration: 1e9 });
      expect(interval().value).toBe('5');
      expect(duration().value).toBe('5');
      expect(screen.getByText(/set to change every 0\.1 seconds, faster than HOPS allows, so it now changes every 5 seconds\. Save to keep that\./i)).toBeInTheDocument();
      expect(screen.getByText(/set to take 1,000,000,000 seconds, longer than HOPS allows, so it now takes 5 seconds\. Save to keep that\./i)).toBeInTheDocument();
      await save();
      expect(onSave).toHaveBeenCalledTimes(1);
      expect(onSave.mock.calls[0][0]).toEqual({ kind: 'slideshow', images: imgs, interval: 5, transitionDuration: 5 });
    });

    // One case per typed value, the field found once (review 3.6c list r2, N6: each label and role lookup walks the
    // modal's large list, and five of each in one case passed 5 s under the full run's load); each checks the same things.
    it.each(['0.1', '99999', '-5', '4'])('a typed interval outside the bounds (%s) is refused with the range, never clamped (rulebook 21)', async (typed) => {
      const { onSave } = open('tab', { kind: 'slideshow', images: imgs, interval: 30 });
      const field = interval();
      await fireEvent.input(field, { target: { value: typed } });
      expect(field.value).toBe(typed);
      expect(field).toHaveAttribute('aria-invalid', 'true');
      expect(screen.getAllByText('Enter a whole number of seconds from 5 to 3,600.').length).toBeGreaterThan(0);
      await save();
      expect(onSave).not.toHaveBeenCalled();
    });

    // In the same dialog, a refused value then a good one: the error goes and Save saves (review 3.6c list r3, P2).
    it('a typed interval at the top of the bounds, after a refused one, clears the error and is saved (rulebook 21)', async () => {
      const { onSave } = open('tab', { kind: 'slideshow', images: imgs, interval: 30 });
      const field = interval();
      await fireEvent.input(field, { target: { value: '4' } });
      expect(field).toHaveAttribute('aria-invalid', 'true');
      await save();
      expect(onSave).not.toHaveBeenCalled();
      await fireEvent.input(field, { target: { value: '3600' } });
      expect(field).not.toHaveAttribute('aria-invalid', 'true');
      expect(screen.queryByText('Enter a whole number of seconds from 5 to 3,600.')).toBeNull();
      await save();
      expect(onSave.mock.calls[0][0]).toEqual({ kind: 'slideshow', images: imgs, interval: 3600 });
    });

    it('the transition duration\'s Reset says Default and saves it absent (decision 5)', async () => {
      const { onSave } = open('tab', { kind: 'slideshow', images: imgs, transitionDuration: 3 });
      await fireEvent.click(screen.getByRole('button', { name: 'Reset to default: transition duration' }));
      expect(duration().closest('[data-range-field]')!.textContent).toContain('Default');
      await save();
      expect(onSave.mock.calls[0][0]).toEqual({ kind: 'slideshow', images: imgs });
    });

    it('in-range values show no note and round-trip unchanged', async () => {
      const bg: Background = { kind: 'slideshow', images: imgs, interval: 120, transitionDuration: 1.5 };
      const { onSave } = open('tab', structuredClone(bg));
      expect(screen.queryByText(/is outside/i)).toBeNull();
      await save();
      expect(onSave.mock.calls[0][0]).toEqual(bg);
    });
  });
});

// The folder background is backgrounds only. Edit folder owns the folder's colour; the
// dashboard and tab levels keep every option; a stored folder colour background is never dropped.
describe('folder background: backgrounds only', () => {
  const typeButtons = () =>
    Array.from(document.querySelectorAll('[aria-labelledby="bg-type-label"] button')).map((b) => b.textContent?.trim());

  it('"Its own background" offers Image and Slideshow only — no Color, no None', async () => {
    open('folder');
    expect(screen.queryByRole('button', { name: /^Image$/ })).toBeNull(); // nothing to pick until "Its own background"
    await fireEvent.click(pictureOption());
    expect(typeButtons()).toEqual(['Image', 'Slideshow']);
    expect(screen.queryByRole('button', { name: /^Colour$/ })).toBeNull();
    expect(screen.queryByRole('button', { name: /^None$/ })).toBeNull();
  });

  it('the dashboard and tab levels keep None, Color, Image and Slideshow', async () => {
    for (const level of ['dashboard', 'tab'] as const) {
      const { unmount } = render(BackgroundConfigModal, { runtime: MOVING, level, onSave: vi.fn(), onCancel: vi.fn() });
      await setInherit(level, false); // a background of its own: the type buttons show
      expect(typeButtons()).toEqual(['None', 'Colour', 'Image', 'Slideshow']);
      unmount();
    }
  });

  it('"Its own background" with nothing picked is refused visibly (never saved as nothing)', async () => {
    const { onSave } = open('folder');
    await fireEvent.click(pictureOption());
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toMatch(/Choose a background/i);
  });

  it('no background, untouched: Save gives back no background', async () => {
    const { onSave } = open('folder');
    await save();
    expect(onSave).toHaveBeenCalledWith(undefined, []);
  });

  it('choosing what\'s behind removes its own background, said before Save; there is nothing kept to remove', async () => {
    const { onSave } = open('folder', { kind: 'picture', picture: 'preset:network-grid.jpg' });
    await fireEvent.click(behindOption());
    expect(screen.getByText("This folder's own background is removed when you save.")).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /^Remove it/ })).toBeNull();
    await save();
    expect(onSave).toHaveBeenCalledWith(undefined, []);
  });

  describe('a stored colour background (from before folders took their colour from Edit folder)', () => {
    const colourBg: Background = { kind: 'colour', color: '#123456', opacity: 0.6 };
    const legacyOption = () => screen.getByRole('radio', { name: /^Colour background \(set the folder colour instead\)/ }) as HTMLInputElement;

    it('is shown as "Colour background (set the folder colour instead)", ticked, with its colour', () => {
      open('folder', colourBg);
      expect(legacyOption().checked).toBe(true);
      expect(screen.getByText(/This folder still has an old-style colour background\. Folder colours are now set under Colour in Edit folder/)).toBeInTheDocument();
      expect(screen.queryByText(/#123456/)).toBeNull();
      expect(screen.queryByRole('button', { name: /^Colour$/ })).toBeNull();
    });

    it('is kept exactly when saved untouched (never dropped silently)', async () => {
      for (const bg of [colourBg, { ...colourBg, future: 1 } as unknown as Background]) {
        const { onSave } = open('folder', structuredClone(bg));
        await save();
        expect(onSave.mock.calls[0][0]).toEqual(bg);
        document.body.innerHTML = '';
      }
    });

    it('"Use as folder colour" hands the colour to the folder dialog', async () => {
      const onUseAsFolderColour = vi.fn();
      render(BackgroundConfigModal, { runtime: MOVING, level: 'folder', background: colourBg, onSave: vi.fn(), onCancel: vi.fn(), onUseAsFolderColour });
      await fireEvent.click(screen.getByRole('button', { name: 'Use as folder colour' }));
      expect(onUseAsFolderColour).toHaveBeenCalledTimes(1);
    });

    it('a colour that is not #rrggbb says why it cannot be used (no button)', () => {
      render(BackgroundConfigModal, { runtime: MOVING,
        level: 'folder', background: { kind: 'colour', color: 'rebeccapurple' }, onSave: vi.fn(), onCancel: vi.fn(), onUseAsFolderColour: vi.fn()
      });
      expect(screen.queryByRole('button', { name: 'Use as folder colour' })).toBeNull();
      expect(screen.getByText("Its colour can't be read, so it can't become the folder colour. Pick a colour under Colour in Edit folder instead.")).toBeInTheDocument();
    });

    it('choosing "No background of its own" removes it, and says so before Save', async () => {
      const { onSave } = open('folder', colourBg);
      await fireEvent.click(behindOption());
      expect(screen.getByText(/colour background is removed when you save/i)).toBeInTheDocument();
      await save();
      expect(onSave).toHaveBeenCalledWith(undefined, []);
    });

    it('choosing "Its own background" replaces it with a background', async () => {
      const { onSave } = open('folder', colourBg);
      await fireEvent.click(pictureOption());
      await choose('Dark server racks');
      await save();
      expect(onSave.mock.calls[0][0]).toMatchObject({ kind: 'picture', picture: 'preset:network-grid.jpg' });
    });
  });
});

// Task 53 (C2): deleting a background from the picker asks Settings › Backgrounds' own question: where it
// is used, read now, with Locate, and "Delete anyway"; never a generic warning that points elsewhere.
describe('BackgroundConfigModal: deleting a background is the Backgrounds page delete', () => {
  it('a background in use lists its places first; Delete anyway deletes it and drops it from the gallery', async () => {
    const api = await import('$lib/utils/api');
    server.yours = [mine(7, 'Rack room')];
    const place = { kind: 'tab', id: 't1', name: 'Media', tabId: 't1', tab: 'Media', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' };
    vi.mocked(api.getPictureUsage).mockResolvedValue(pictureUsage({ 'yours:7': [place] }));
    vi.mocked(api.deletePicture).mockImplementation(async () => {
      server.yours = [];
      return { message: 'Deleted "Rack room"; 1 place no longer shows it', changed: 1 };
    });
    pointers.set('/pictures/7.jpg', 'yours:7');
    syncPics();
    open('tab', { kind: 'picture', picture: 'yours:7' });
    const del = await screen.findByRole('button', { name: 'Delete Rack room' });
    await fireEvent.click(del);
    const dlg = await screen.findByRole('dialog', { name: 'Delete "Rack room"?' });
    const places = within(dlg).getByRole('list', { name: 'Where it is used' });
    expect(within(places).getAllByRole('listitem').map((li) => li.querySelector('.where')?.textContent)).toEqual(['Home › Media']);
    // Opened while editing: the place is named, with no Locate that would leave the edit (Task 123).
    expect(within(dlg).queryByRole('button', { name: /Locate/ })).toBeNull();
    expect(dlg.textContent).not.toContain('open Settings › Backgrounds');
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Delete anyway' }));
    await waitFor(() => expect(api.deletePicture).toHaveBeenCalledWith('background', 'yours:7', { clear: true }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Delete "Rack room"?' })).toBeNull());
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Delete Rack room' })).toBeNull());
    // The background no longer uses it.
    expect(document.querySelector('[data-chosen-picture]')?.textContent).toContain('No background chosen yet');
  });

  // Task 68 (C1): where it is used couldn't be read. The question says so, the delete goes without
  // clear, the server refuses a background in use, and the in-use question opens with its places (as icons).
  it("a background whose use couldn't be checked is refused by the server when in use, and the places are shown", async () => {
    const api = await import('$lib/utils/api');
    server.yours = [mine(7, 'Rack room')];
    vi.mocked(api.getPictureUsage).mockRejectedValue(new Error('layout unreadable'));
    const place = { kind: 'tab', id: 't1', name: 'Media', tabId: 't1', tab: 'Media', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' };
    vi.mocked(api.deletePicture).mockReset();
    vi.mocked(api.deletePicture).mockRejectedValueOnce(new api.PictureInUseError('This background is used in 1 place.', [place]));
    confirmMock.mockResolvedValue(true);
    const asked = confirmMock;
    pointers.set('/pictures/7.jpg', 'yours:7');
    syncPics();
    open('tab', { kind: 'picture', picture: 'yours:7' });
    await fireEvent.click(await screen.findByRole('button', { name: 'Delete Rack room' }));
    await waitFor(() => expect(asked).toHaveBeenCalled());
    expect(asked.mock.calls[0][0].message).toContain("Where it is used couldn't be checked (layout unreadable), so HOPS checks before deleting and stops if it is in use.");
    await waitFor(() => expect(api.deletePicture).toHaveBeenCalledWith('background', 'yours:7', { clear: false }));
    const dlg = await screen.findByRole('dialog', { name: 'Delete "Rack room"?' });
    expect(within(within(dlg).getByRole('list', { name: 'Where it is used' })).getAllByRole('listitem')).toHaveLength(1);
    // Not deleted: it is still in the gallery, and the only way on is "Delete anyway" (or Cancel).
    expect(screen.getByRole('button', { name: 'Delete Rack room' })).toBeTruthy();
    expect(within(dlg).getByRole('button', { name: 'Cancel' })).toBeTruthy();
    confirmMock.mockReset();
    vi.mocked(api.getPictureUsage).mockResolvedValue(pictureUsage());
  });
});

// Task 53 fix round 1 (M3): Ctrl+Enter saves wherever focus is in the picker, footer included.
describe('BackgroundConfigModal: Ctrl+Enter', () => {
  it('saves with focus on a footer button, as in the body', async () => {
    const { onSave } = open('tab', { kind: 'colour', color: '#123456' });
    const dlg = screen.getByRole('dialog', { name: /background$/i });
    const cancel = within(dlg).getByRole('button', { name: 'Cancel' });
    cancel.focus();
    await fireEvent.keyDown(cancel, { key: 'Enter', ctrlKey: true });
    expect(onSave).toHaveBeenCalledTimes(1);
  });
});

// The Save lookup above refuses a button the admin can't reach (review 3.6c list r3, P2).
describe('the Save lookup', () => {
  it.each(['aria-hidden="true"', 'inert'])('refuses a Save inside a container marked %s', (mark) => {
    const root = document.createElement('div');
    root.innerHTML = `<div ${mark}><button>Save</button></div>`;
    document.body.append(root);
    try {
      expect(() => reachableSave(root)).toThrow();
    } finally {
      root.remove();
    }
  });
  it('takes a Save the admin can reach', () => {
    const root = document.createElement('div');
    root.innerHTML = '<div><button>Save</button></div>';
    document.body.append(root);
    try {
      expect(reachableSave(root).textContent).toBe('Save');
    } finally {
      root.remove();
    }
  });
});
