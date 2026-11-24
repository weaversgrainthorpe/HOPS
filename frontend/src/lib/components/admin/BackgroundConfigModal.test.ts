import { describe, it, expect, beforeEach, vi } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import BackgroundConfigModal from './BackgroundConfigModal.svelte';
import type { Background } from '$lib/types';

// One picker at every level.
const getBackgrounds = vi.fn();
const confirmMock = vi.hoisted(() => vi.fn());
vi.mock('$lib/stores/confirmModal', async (orig) => ({ ...(await orig<object>()), confirm: (...a: unknown[]) => confirmMock(...a) }));

vi.mock('$lib/utils/api', async (orig) => ({
  ...(await orig<object>()),
  getBackgrounds: (...a: unknown[]) => getBackgrounds(...a),
  uploadBackground: vi.fn(),
  deleteBackground: vi.fn(),
  getBackgroundUsage: vi.fn().mockResolvedValue({ uses: {}, files: {} }),
  createBackgroundCategory: vi.fn(),
  previewBackgroundFromAddress: vi.fn(),
  addBackgroundFromAddress: vi.fn(),
  getBackgroundWebAddresses: vi.fn().mockResolvedValue({ addresses: [], running: false, fetchedAt: '' }),
  copyBackgroundsIntoHops: vi.fn(),
  BackgroundInUseError: class BackgroundInUseError extends Error {
    usage: unknown[];
    constructor(message: string, usage: unknown[]) {
      super(message);
      this.usage = usage;
    }
  }
}));

beforeEach(() => {
  getBackgrounds.mockReset();
  getBackgrounds.mockResolvedValue({ categories: [], images: [] });
});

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
const save = () => fireEvent.click(within(screen.getByRole('dialog', { name: /background$/i })).getByRole('button', { name: 'Save' }));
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
    open('dashboard', { type: 'image', value: '/presets/network-grid.jpg' });
    expect(screen.queryByText(/Individual backgrounds per tab/i)).toBeNull();
  });

  it('folder level hides the overlay darkness and blur; tab level shows them', () => {
    const bg: Background = { type: 'image', value: '/presets/network-grid.jpg' };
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
    expect(out).toMatchObject({ type: 'image', value: '/presets/network-grid.jpg' });
    expect(out).not.toHaveProperty('overlayOpacity');
    expect(out).not.toHaveProperty('overlayBlur');
  });

  it('choosing a background marks exactly one row Chosen, and the list is the shared one (PreviewThumb, no hover preview)', async () => {
    open('dashboard', { type: 'image', value: '/presets/dark-gradient.jpg' });
    await choose('Dark server racks');
    const chosen = document.querySelectorAll('[data-picture-list] [data-chosen]');
    expect(chosen).toHaveLength(1);
    expect(chosen[0].getAttribute('data-bg-url')).toBe('/presets/network-grid.jpg');
    expect(chosen[0].textContent).toContain('Chosen');
    // The row draws the preset with this build's version (presetUrl); the stored value stays plain.
    expect(chosen[0].querySelector('img[src="/presets/network-grid.jpg?v=testpresets"]')).not.toBeNull();
    expect(within(chosen[0] as HTMLElement).getByRole('button', { name: /^Preview / })).toBeTruthy();
    expect(document.querySelector('.hover-preview')).toBeNull();
    // The chosen background is named above the list.
    expect(document.querySelector('[data-chosen-picture]')?.textContent).toContain('Dark server racks');
  });

  it('a slideshow: Add to slideshow and Remove from slideshow on each row', async () => {
    const { onSave } = open('tab', { type: 'slideshow', images: ['/presets/dark-gradient.jpg'] });
    await fireEvent.input(await screen.findByRole('searchbox', { name: 'Search' }), { target: { value: 'Dark server racks' } });
    await fireEvent.click(await screen.findByRole('button', { name: 'Add Dark server racks to the slideshow' }));
    await fireEvent.input(screen.getByRole('searchbox', { name: 'Search' }), { target: { value: 'Teal to navy' } });
    await fireEvent.click(await screen.findByRole('button', { name: 'Remove Teal to navy from the slideshow' }));
    await save();
    expect((onSave.mock.calls[0][0] as Background).images).toEqual(['/presets/network-grid.jpg']);
  });

  describe('plain on/off wording per level', () => {
    const pic: Background = { type: 'image', value: '/presets/network-grid.jpg' };
    const kept = { inherit: true, ...pic } as Background;

    it('dashboard: a labelled checkbox "Show background" with the On/Off word, on by default', () => {
      open('dashboard', pic);
      expect(showSwitch().checked).toBe(true);
      expect(showSwitch().closest('label')?.textContent?.trim()).toBe('On');
      expect(screen.queryByRole('switch')).toBeNull();
      expect(screen.getByText('Shown behind the whole dashboard.')).toBeInTheDocument();
      expect(screen.queryByText(/keep this background stored/i)).toBeNull();
    });
    it('dashboard off: says the background is kept', () => {
      open('dashboard', kept);
      expect(showSwitch().checked).toBe(false);
      expect(showSwitch().closest('label')?.textContent?.trim()).toBe('Off');
      expect(screen.getByText('No background. Your chosen background is kept, so turning this back on restores it.')).toBeInTheDocument();
    });
    it('tab: a radio group, "Same as the dashboard" / "Its own background"', () => {
      open('tab', pic);
      const group = screen.getByRole('radiogroup', { name: /tab background/i });
      expect(group).toBeInTheDocument();
      expect(sameOption().labels?.[0].textContent?.trim()).toBe('Same as the dashboard');
      expect(ownOption().checked).toBe(true);
      expect(screen.queryByRole('checkbox', { name: 'Show background' })).toBeNull();
    });
    it('tab same-as: the kept-picture help text', () => {
      open('tab', kept);
      expect(sameOption().checked).toBe(true);
      expect(screen.getByText("This tab's own background is kept for when you switch back.")).toBeInTheDocument();
    });
    it('folder: "No background of its own — show what\'s behind" / "Its own background"', () => {
      open('folder', kept);
      expect(screen.getByRole('radiogroup', { name: /folder background/i })).toBeInTheDocument();
      expect(behindOption().checked).toBe(true);
      expect(pictureOption().checked).toBe(false);
      expect(screen.queryByRole('radio', { name: /^Same as / })).toBeNull();
      expect(screen.getByText("This folder's own background is kept for when you switch back.")).toBeInTheDocument();
    });
    it('folder with no background starts on "No background of its own"', () => {
      open('folder');
      expect(behindOption().checked).toBe(true);
    });
    it('no level, in either state, says "uses the background below"', () => {
      for (const level of ['dashboard', 'tab', 'folder'] as const) {
        for (const bg of [pic, kept]) {
          const { unmount } = render(BackgroundConfigModal, { runtime: MOVING, level, background: bg, onSave: vi.fn(), onCancel: vi.fn() });
          expect(document.body.textContent).not.toMatch(/uses the background below/i);
          unmount();
        }
      }
    });
    it('choosing "Same as" sets inherit:true and keeps the background; switching back restores it', async () => {
      const { onSave } = open('folder', { ...pic, opacity: 0.4 });
      await fireEvent.click(behindOption());
      await save();
      expect(onSave.mock.calls[0][0]).toEqual({ ...pic, opacity: 0.4, inherit: true });
      document.body.innerHTML = '';
      const r = open('folder', structuredClone(onSave.mock.calls[0][0]));
      await fireEvent.click(pictureOption());
      await save();
      expect(r.onSave.mock.calls[0][0]).toEqual({ ...pic, opacity: 0.4 });
    });
  });

  describe('exact round trip', () => {
    const cases: [Level, Background][] = [
      ['dashboard', { type: 'slideshow', images: ['/presets/network-grid.jpg'], interval: 40, transition: 'kenburns', transitionDuration: 2, overlayOpacity: 0.4, overlayBlur: 3 }],
      ['tab', { type: 'image', value: '/backgrounds/a.jpg' }],
      ['folder', { type: 'color', value: '#123456', opacity: 0.3 }],
      ['folder', { type: 'image', value: '/presets/network-grid.jpg', overlayOpacity: 0.3, fit: 'contain' }],
      ['tab', { inherit: true, type: 'slideshow', images: ['/backgrounds/a.jpg'], value: '/backgrounds/old.jpg' }],
      ['tab', { inherit: true }],
      ['folder', { type: 'image', value: '/backgrounds/a.jpg', future: { x: 1 } } as unknown as Background]
    ];
    for (const [level, bg] of cases) {
      it(`a no-op open + Save gives back an equal background (${level}: ${JSON.stringify(bg)})`, async () => {
        const { onSave } = open(level, structuredClone(bg));
        await save();
        expect(onSave).toHaveBeenCalledTimes(1);
        expect(onSave.mock.calls[0][0]).toEqual(bg);
      });
    }

    it('an unknown key survives Inherit on and off', async () => {
      const bg = { type: 'image', value: '/backgrounds/a.jpg', future: 'kept' } as unknown as Background;
      let r = open('tab', structuredClone(bg));
      await setInherit('tab', true);
      await save();
      const on = r.onSave.mock.calls[0][0];
      expect(on).toEqual({ ...bg, inherit: true });
      document.body.innerHTML = '';
      r = open('tab', structuredClone(on));
      await setInherit('tab', false);
      await save();
      expect(r.onSave.mock.calls[0][0]).toEqual(bg);
    });

    it('a slideshow keeps a stored value, and changing one field writes only that field', async () => {
      const bg: Background = { type: 'slideshow', images: ['/presets/network-grid.jpg'], value: '/backgrounds/old.jpg' };
      const { onSave } = open('folder', structuredClone(bg));
      await fireEvent.input(screen.getByLabelText(/^Background opacity/), { target: { value: '50' } });
      await save();
      expect(onSave.mock.calls[0][0]).toEqual({ ...bg, opacity: 0.5 });
    });

    it('an unsafe saved slideshow image is reported inline and blocks Save (never re-saved silently)', async () => {
      const { onSave } = open('tab', { type: 'slideshow', images: ['/presets/network-grid.jpg', 'javascript:alert(1)'] });
      const alerts = () => screen.getAllByRole('alert').map((a) => a.textContent ?? '');
      expect(alerts().some((t) => /can't be used/i.test(t) && t.includes('javascript:alert(1)'))).toBe(true);
      await save();
      expect(onSave).not.toHaveBeenCalled();
      expect(alerts().some((t) => /remove it to save/i.test(t))).toBe(true);
    });
  });

  it('Inherit keeps the stored background and sets inherit: true', async () => {
    const images = ['/presets/network-grid.jpg', '/presets/data-center.jpg'];
    const { onSave } = open('tab', { type: 'slideshow', images, interval: 40 });
    expect(inheritIsOn('tab')).toBe(false);
    await setInherit('tab', true);
    expect(screen.getByText(/own background is kept/i)).toBeInTheDocument();
    await save();
    expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ inherit: true, type: 'slideshow', images, interval: 40 }));
  });

  it('Inherit keeps a single image value', async () => {
    const { onSave } = open('folder', { type: 'image', value: '/backgrounds/a.jpg' });
    await setInherit('folder', true);
    await save();
    expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ inherit: true, type: 'image', value: '/backgrounds/a.jpg' }));
  });

  it('turning Inherit off restores the kept background', async () => {
    const { onSave } = open('dashboard', { inherit: true, type: 'image', value: '/backgrounds/a.jpg', opacity: 0.4 });
    expect(inheritIsOn('dashboard')).toBe(true);
    await setInherit('dashboard', false);
    await save();
    const out = onSave.mock.calls[0][0] as Background;
    expect(out).toMatchObject({ type: 'image', value: '/backgrounds/a.jpg', opacity: 0.4 });
    expect(out.inherit).toBeFalsy();
  });

  it('a bare inherit form opens with Inherit on and saves as inherit', async () => {
    const { onSave } = open('tab', { inherit: true });
    expect(inheritIsOn('tab')).toBe(true);
    await save();
    expect(onSave).toHaveBeenCalledWith({ inherit: true });
  });

  it('one opacity slider (the shared OpacitySlider, in %) writes background.opacity (0–1)', async () => {
    const { onSave } = open('folder', { type: 'image', value: '/presets/network-grid.jpg' });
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
    const { onSave } = open('tab', { type: 'color', value: '#112233', opacity: 7 });
    await save();
    expect((onSave.mock.calls[0][0] as Background).opacity).toBe(1);
  });

  it('a Colour background uses the shared swatch picker (no "none" swatch: a colour is needed)', async () => {
    const { onSave } = open('tab', { type: 'color', value: '#ef4444' });
    expect(document.querySelector('input[type="color"]:not(.custom-picker-input)')).toBeNull();
    expect(screen.getByRole('button', { name: 'Red' }).getAttribute('aria-pressed')).toBe('true');
    expect(screen.queryByRole('button', { name: 'None (use theme default)' })).toBeNull();
    await fireEvent.click(screen.getByRole('button', { name: 'Blue' }));
    await save();
    expect((onSave.mock.calls[0][0] as Background).value).toBe('#3b82f6');
  });

  it('a stored colour that is not a swatch keeps a swatch of its own: shown, picked again after another, never changed silently', async () => {
    const { onSave } = open('tab', { type: 'color', value: '#123457' });
    const kept = screen.getByRole('button', { name: 'Your colour' });
    expect(kept.getAttribute('aria-pressed')).toBe('true');
    await fireEvent.click(screen.getByRole('button', { name: 'Red' }));
    expect(screen.getByRole('button', { name: 'Your colour' }).getAttribute('aria-pressed')).toBe('false');
    await fireEvent.click(screen.getByRole('button', { name: 'Your colour' }));
    await save();
    expect((onSave.mock.calls[0][0] as Background).value).toBe('#123457');
  });

  it('a stored free-text colour (not hex) is shown and kept as it is', async () => {
    const { onSave } = open('tab', { type: 'color', value: 'rebeccapurple' });
    expect(screen.getByRole('button', { name: 'Your colour' }).getAttribute('aria-pressed')).toBe('true');
    await save();
    expect((onSave.mock.calls[0][0] as Background).value).toBe('rebeccapurple');
  });

  it('a stored colour the browser cannot draw gets a "?" swatch, still selected, and is saved back as it is', async () => {
    vi.stubGlobal('CSS', { supports: (_p: string, v: string) => v !== 'not-a-colour' });
    try {
      const { onSave } = open('tab', { type: 'color', value: 'not-a-colour' });
      const kept = screen.getByRole('button', { name: "Your colour (it can't be shown)" });
      expect(kept.getAttribute('aria-pressed')).toBe('true');
      expect(kept.classList.contains('unknown')).toBe(true);
      expect(kept.textContent?.trim()).toBe('?');
      await save();
      expect((onSave.mock.calls[0][0] as Background).value).toBe('not-a-colour');
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('a colour background gets the opacity slider too (dashboard and tab levels)', () => {
    open('tab', { type: 'color', value: '#112233' });
    expect(screen.getByLabelText(/^Background opacity/)).toBeInTheDocument();
  });

  it('an upload made in the picker is chosen (as From address): the one background, or every one into the slideshow', async () => {
    const api = await import('$lib/utils/api');
    const up = (id: string) => ({ id, name: id, url: `/backgrounds/${id}.jpg`, category: 'uploaded', source: 'uploaded' as const });
    vi.mocked(api.uploadBackground).mockResolvedValueOnce(up('u1')).mockResolvedValueOnce(up('u2'));
    getBackgrounds.mockResolvedValue({ categories: [], images: [up('u1'), up('u2')] });
    const { onSave } = open('tab', { type: 'slideshow', images: ['/presets/network-grid.jpg'] });
    const input = await screen.findByLabelText('Choose backgrounds to upload');
    const files = ['u1.jpg', 'u2.jpg'].map((n) => new File([new Uint8Array([255, 216, 255])], n, { type: 'image/jpeg' }));
    Object.defineProperty(input, 'files', { value: files, configurable: true });
    await fireEvent.change(input);
    await waitFor(() => expect(document.querySelectorAll('.selected-image')).toHaveLength(3));
    await save();
    expect((onSave.mock.calls[0][0] as Background).images).toEqual(['/presets/network-grid.jpg', '/backgrounds/u1.jpg', '/backgrounds/u2.jpg']);
  });

  // Task 155: HOPS copies web-address backgrounds into HOPS by itself; one it couldn't copy keeps the
  // "Not copied into HOPS yet" mark, with why, and Retry (never "Online only" / "Copy into HOPS").
  it('a background HOPS couldn\'t copy is marked with why, and Retry copies it and uses the copy', async () => {
    const api = await import('$lib/utils/api');
    vi.mocked(api.getBackgroundWebAddresses).mockResolvedValue({
      addresses: [{ url: 'https://img.example.invalid/photo.jpg', reason: 'no answer within 5 seconds', uses: [] }],
      running: false,
      fetchedAt: ''
    });
    vi.mocked(api.copyBackgroundsIntoHops).mockResolvedValue({ copied: { 'https://img.example.invalid/photo.jpg': '/backgrounds/addr-1.png' }, failed: {}, notTried: [], limitWords: '' });
    const { onSave } = open('tab', { type: 'slideshow', images: ['https://img.example.invalid/photo.jpg', '/presets/network-grid.jpg'] });
    await waitFor(() =>
      expect(document.querySelector('[data-not-copied]')?.textContent).toContain('https://img.example.invalid/photo.jpg: no answer within 5 seconds.')
    );
    expect(document.querySelector('[data-not-copied]')?.textContent).toContain("HOPS couldn't copy one background in this slideshow into HOPS yet, so the slideshow skips it until a copy works (HOPS never loads a background from another site).");
    // Task 166 (owner, NE17): never loaded from the other site, in the slide's preview or anywhere.
    expect(document.body.innerHTML).not.toMatch(/src="https?:/);
    expect(document.body.innerHTML).not.toMatch(/url\(&quot;https?:|url\("https?:/);
    expect(document.body.textContent).not.toContain('Copy into HOPS');
    expect(document.body.textContent).not.toContain('Online only');
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await waitFor(() => expect(api.copyBackgroundsIntoHops).toHaveBeenCalledWith(['https://img.example.invalid/photo.jpg']));
    await waitFor(() => expect(document.querySelector('[data-not-copied]')).toBeNull());
    await save();
    expect((onSave.mock.calls[0][0] as Background).images).toEqual(['/backgrounds/addr-1.png', '/presets/network-grid.jpg']);
  });

  it('a single background still at another site says "Not copied into HOPS yet: <why>." and a failed Retry is said', async () => {
    const api = await import('$lib/utils/api');
    vi.mocked(api.getBackgroundWebAddresses).mockResolvedValue({
      addresses: [{ url: 'https://img.example.invalid/gone.jpg', reason: 'the site answered with an error (HTTP 404 Not Found)', uses: [] }],
      running: false,
      fetchedAt: ''
    });
    vi.mocked(api.copyBackgroundsIntoHops).mockResolvedValue({ copied: {}, failed: { 'https://img.example.invalid/gone.jpg': 'the site answered with an error (HTTP 404 Not Found)' }, notTried: [], limitWords: '' });
    const { onSave } = open('tab', { type: 'image', value: 'https://img.example.invalid/gone.jpg' });
    await waitFor(() =>
      expect(document.querySelector('[data-chosen-picture] [data-not-copied]')?.textContent).toBe(
        'Not copied into HOPS yet: the site answered with an error (HTTP 404 Not Found). Until a copy works, only the colour behind it shows. Click Retry to copy it into HOPS now.'
      )
    );
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await waitFor(() =>
      expect(screen.getAllByRole('alert').some((a) => (a.textContent ?? '').includes('Couldn\'t copy "https://img.example.invalid/gone.jpg" into HOPS: the site answered with an error (HTTP 404 Not Found). Check that the address opens in your browser, then click Retry.'))).toBe(true)
    );
    await save();
    expect(onSave.mock.calls[0][0]).toMatchObject({ type: 'image', value: 'https://img.example.invalid/gone.jpg' });
  });

  it("a stored single background that can't be used blocks Save with a visible error", async () => {
    const { onSave } = open('tab', { type: 'image', value: 'javascript:alert(1)' });
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getAllByRole('alert').some((a) => /can't be used/i.test(a.textContent ?? ''))).toBe(true);
  });

  it('an empty slideshow is refused visibly', async () => {
    const { onSave } = open('folder', { type: 'slideshow', images: [] });
    await save();
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByRole('alert').textContent).toMatch(/at least one image/i);
  });

  it('None saves no background (tab level)', async () => {
    const { onSave } = open('tab', { type: 'image', value: '/presets/network-grid.jpg' });
    await fireEvent.click(screen.getByRole('button', { name: /^None$/ }));
    await save();
    expect(onSave).toHaveBeenCalledWith(undefined);
  });

  it('a failed library load is visible (bundled presets only)', async () => {
    getBackgrounds.mockRejectedValue(new Error('HTTP 500'));
    open('tab', { type: 'image', value: '/presets/network-grid.jpg' });
    // The shared load-error look: what failed, why, what is shown instead, and Retry.
    const alert = await waitFor(() => {
      const el = document.querySelector('[data-load-error]');
      expect(el).not.toBeNull();
      return el as HTMLElement;
    });
    expect(alert).toHaveTextContent("Couldn't load your backgrounds: HTTP 500. Only the built-in backgrounds are shown.");
    expect(alert.querySelector('button[data-action="retry"]')).not.toBeNull();
  });

  describe('slideshow timing is bounded', () => {
    const imgs = ['/presets/network-grid.jpg', '/presets/dark-gradient.jpg'];
    const interval = () => screen.getByLabelText(/^Rotation interval/) as HTMLInputElement;
    const duration = () => screen.getByLabelText(/^Transition duration/) as HTMLInputElement;

    it('the inputs carry the bounds', () => {
      open('tab', { type: 'slideshow', images: imgs });
      // The interval says its range in its hint (AmountField: text, refused out of range).
      expect(screen.getByText('How long each background shows, from 5 to 3600 seconds.')).toBeInTheDocument();
      expect(duration().min).toBe('0.5');
      expect(duration().max).toBe('5');
    });

    it("a stored timing that isn't a number is said as unusable, never as too fast or too slow (fix round 1, M1)", () => {
      open('tab', { type: 'slideshow', images: imgs, interval: 'abc' as unknown as number, transitionDuration: 0 });
      expect(screen.getByText(/saved interval isn't a number HOPS can use, so it now changes every \d+ seconds\. Save to keep that\./)).toBeInTheDocument();
      expect(screen.getByText(/saved transition time isn't a number HOPS can use, so it now takes [\d.]+ seconds\. Save to keep that\./)).toBeInTheDocument();
      expect(screen.queryByText(/than HOPS allows/)).toBeNull();
    });

    it('a stored out-of-range value is shown clamped, says so, and is saved clamped (never refused)', async () => {
      const { onSave } = open('tab', { type: 'slideshow', images: imgs, interval: 0.1, transitionDuration: 1e9 });
      expect(interval().value).toBe('5');
      expect(duration().value).toBe('5');
      expect(screen.getByText(/set to change every 0\.1 seconds, faster than HOPS allows, so it now changes every 5 seconds\. Save to keep that\./i)).toBeInTheDocument();
      expect(screen.getByText(/set to take 1000000000 seconds, longer than HOPS allows, so it now takes 5 seconds\. Save to keep that\./i)).toBeInTheDocument();
      await save();
      expect(onSave).toHaveBeenCalledTimes(1);
      expect(onSave.mock.calls[0][0]).toEqual({ type: 'slideshow', images: imgs, interval: 5, transitionDuration: 5 });
    });

    it('a typed interval outside the bounds is refused with the range, never clamped (rulebook 21)', async () => {
      const { onSave } = open('tab', { type: 'slideshow', images: imgs, interval: 30 });
      for (const typed of ['0.1', '99999', '-5', '4']) {
        await fireEvent.input(interval(), { target: { value: typed } });
        expect(interval().value).toBe(typed);
        expect(interval().getAttribute('aria-invalid')).toBe('true');
        expect(screen.getAllByText('Enter a whole number of seconds from 5 to 3600.').length).toBeGreaterThan(0);
        await save();
        expect(onSave).not.toHaveBeenCalled();
      }
      await fireEvent.input(interval(), { target: { value: '3600' } });
      await save();
      expect(onSave.mock.calls[0][0]).toEqual({ type: 'slideshow', images: imgs, interval: 3600 });
    });

    it('in-range values show no note and round-trip unchanged', async () => {
      const bg: Background = { type: 'slideshow', images: imgs, interval: 120, transitionDuration: 1.5 };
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

  it('the dashboard and tab levels keep None, Color, Image and Slideshow', () => {
    for (const level of ['dashboard', 'tab'] as const) {
      const { unmount } = render(BackgroundConfigModal, { runtime: MOVING, level, onSave: vi.fn(), onCancel: vi.fn() });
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
    expect(onSave).toHaveBeenCalledWith(undefined);
  });

  it('a kept background can be removed for good ("Remove it")', async () => {
    const { onSave } = open('folder', { inherit: true, type: 'image', value: '/presets/network-grid.jpg' });
    await fireEvent.click(screen.getByRole('button', { name: /^Remove it/ }));
    expect(screen.queryByText(/own background is kept/i)).toBeNull();
    await save();
    expect(onSave).toHaveBeenCalledWith(undefined);
  });

  describe('a stored colour background (from before folders took their colour from Edit folder)', () => {
    const colourBg: Background = { type: 'color', value: '#123456', opacity: 0.6 };
    const legacyOption = () => screen.getByRole('radio', { name: /^Colour background \(set the folder colour instead\)/ }) as HTMLInputElement;

    it('is shown as "Colour background (set the folder colour instead)", ticked, with its colour', () => {
      open('folder', colourBg);
      expect(legacyOption().checked).toBe(true);
      expect(screen.getByText(/This folder still has an old-style colour background\. Folder colours are now set under Colour in Edit folder/)).toBeInTheDocument();
      expect(screen.queryByText(/#123456/)).toBeNull();
      expect(screen.queryByRole('button', { name: /^Colour$/ })).toBeNull();
    });

    it('is kept exactly when saved untouched (never dropped silently), switched on or off', async () => {
      for (const bg of [colourBg, { ...colourBg, inherit: true }, { ...colourBg, future: 1 } as unknown as Background]) {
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
        level: 'folder', background: { type: 'color', value: 'rebeccapurple' }, onSave: vi.fn(), onCancel: vi.fn(), onUseAsFolderColour: vi.fn()
      });
      expect(screen.queryByRole('button', { name: 'Use as folder colour' })).toBeNull();
      expect(screen.getByText("Its colour can't be read, so it can't become the folder colour. Pick a colour under Colour in Edit folder instead.")).toBeInTheDocument();
    });

    it('choosing "No background of its own" removes it, and says so before Save', async () => {
      const { onSave } = open('folder', colourBg);
      await fireEvent.click(behindOption());
      expect(screen.getByText(/colour background is removed when you save/i)).toBeInTheDocument();
      await save();
      expect(onSave).toHaveBeenCalledWith(undefined);
    });

    it('choosing "Its own background" replaces it with a background', async () => {
      const { onSave } = open('folder', colourBg);
      await fireEvent.click(pictureOption());
      await choose('Dark server racks');
      await save();
      expect(onSave.mock.calls[0][0]).toMatchObject({ type: 'image', value: '/presets/network-grid.jpg' });
    });
  });
});

// Task 53 (C2): deleting a background from the picker asks Settings › Backgrounds' own question: where it
// is used, read now, with Locate, and "Delete anyway"; never a generic warning that points elsewhere.
describe('BackgroundConfigModal: deleting a background is the Backgrounds page delete', () => {
  it('a background in use lists its places first; Delete anyway deletes it and drops it from the gallery', async () => {
    const api = await import('$lib/utils/api');
    const url = '/backgrounds/rack.jpg';
    getBackgrounds.mockResolvedValue({ categories: [], images: [{ id: 'rk', name: 'Rack room', url, category: 'uploaded', source: 'uploaded' }] });
    vi.mocked(api.getBackgroundUsage).mockResolvedValue({
      fetchedAt: new Date().toISOString(),
      files: {},
      uses: { [url]: [{ kind: 'tab', id: 't1', name: 'Media', tabId: 't1', tab: 'Media', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' }] }
    });
    vi.mocked(api.deleteBackground).mockResolvedValue(undefined);
    open('tab', { type: 'image', value: url });
    const del = await screen.findByRole('button', { name: 'Delete Rack room' });
    await fireEvent.click(del);
    const dlg = await screen.findByRole('dialog', { name: 'Delete "Rack room"?' });
    const places = within(dlg).getByRole('list', { name: 'Where it is used' });
    expect(within(places).getAllByRole('listitem').map((li) => li.querySelector('.where')?.textContent)).toEqual(['Home › Media']);
    // Opened while editing: the place is named, with no Locate that would leave the edit (Task 123).
    expect(within(dlg).queryByRole('button', { name: /Locate/ })).toBeNull();
    expect(dlg.textContent).not.toContain('open Settings › Backgrounds');
    // The server no longer lists it once deleted.
    getBackgrounds.mockResolvedValue({ categories: [], images: [] });
    await fireEvent.click(within(dlg).getByRole('button', { name: 'Delete anyway' }));
    await waitFor(() => expect(api.deleteBackground).toHaveBeenCalledWith('rk', { force: true }));
    await waitFor(() => expect(screen.queryByRole('dialog', { name: 'Delete "Rack room"?' })).toBeNull());
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Delete Rack room' })).toBeNull());
    // The background no longer uses it.
    expect(document.querySelector('[data-chosen-picture]')?.textContent).toContain('No background chosen yet');
  });

  // Task 68 (C1): where it is used couldn't be read. The question says so, the delete goes without
  // force, the server refuses a background in use, and the in-use question opens with its places (as icons).
  it("a background whose use couldn't be checked is refused by the server when in use, and the places are shown", async () => {
    const api = await import('$lib/utils/api');
    const url = '/backgrounds/rack.jpg';
    getBackgrounds.mockResolvedValue({ categories: [], images: [{ id: 'rk', name: 'Rack room', url, category: 'uploaded', source: 'uploaded' }] });
    vi.mocked(api.getBackgroundUsage).mockRejectedValue(new Error('layout unreadable'));
    const place = { kind: 'tab', id: 't1', name: 'Media', tabId: 't1', tab: 'Media', dashboardId: 'd1', dashboardPath: '/home', dashboard: 'Home' };
    vi.mocked(api.deleteBackground).mockReset();
    vi.mocked(api.deleteBackground).mockRejectedValueOnce(new api.BackgroundInUseError('This background is in use in 1 place.', [place] as never));
    confirmMock.mockResolvedValue(true);
    const asked = confirmMock;
    open('tab', { type: 'image', value: url });
    await fireEvent.click(await screen.findByRole('button', { name: 'Delete Rack room' }));
    await waitFor(() => expect(asked).toHaveBeenCalled());
    expect(asked.mock.calls[0][0].message).toContain("Where it is used couldn't be checked (layout unreadable), so HOPS checks before deleting and stops if it is in use.");
    await waitFor(() => expect(api.deleteBackground).toHaveBeenCalledWith('rk', { force: false }));
    const dlg = await screen.findByRole('dialog', { name: 'Delete "Rack room"?' });
    expect(within(within(dlg).getByRole('list', { name: 'Where it is used' })).getAllByRole('listitem')).toHaveLength(1);
    // Not deleted: it is still in the gallery, and the only way on is "Delete anyway" (or Cancel).
    expect(screen.getByRole('button', { name: 'Delete Rack room' })).toBeTruthy();
    expect(within(dlg).getByRole('button', { name: 'Cancel' })).toBeTruthy();
    confirmMock.mockReset();
  });
});

// Task 53 fix round 1 (M3): Ctrl+Enter saves wherever focus is in the picker, footer included.
describe('BackgroundConfigModal: Ctrl+Enter', () => {
  it('saves with focus on a footer button, as in the body', async () => {
    const { onSave } = open('tab', { type: 'color', value: '#123456' });
    const dlg = screen.getByRole('dialog', { name: /background$/i });
    const cancel = within(dlg).getByRole('button', { name: 'Cancel' });
    cancel.focus();
    await fireEvent.keyDown(cancel, { key: 'Enter', ctrlKey: true });
    expect(onSave).toHaveBeenCalledTimes(1);
  });
});
