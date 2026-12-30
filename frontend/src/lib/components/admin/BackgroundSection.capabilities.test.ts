import { PICTURE_RIGHTS_HINT } from '#lib/icons/iconManage.ts';
import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import BackgroundSection from './BackgroundSection.svelte';
import {
  backgroundCapabilities,
  BACKGROUND_CASES,
  BACKGROUND_HINTS,
  type BackgroundCase
} from '#lib/components/background/backgroundCapabilities.ts';
import type { Background } from '#lib/types/index.ts';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { pictureList, pictureRow, listCategory } from '../../../test/pictureListFixture';

// The dialog renders ONLY from the capability table. For every level x context x form
// state the controls on screen are exactly the ones the table lists — no control without an
// effect. (The table's own values are pinned by hand in backgroundCapabilities.test.ts; a few are
// also written out by hand below.)
vi.mock('#lib/utils/api.ts', async (orig) => {
  const f = await import('../../../test/pictureListFixture');
  return {
    ...(await orig<object>()),
    getPictureList: vi.fn().mockResolvedValue(f.pictureList([])),
    getPictureUsage: vi.fn().mockResolvedValue(f.pictureUsage()),
    uploadPicture: vi.fn(),
    deletePicture: vi.fn()
  };
});

const IMGS = ['preset:network-grid.jpg', 'preset:dark-gradient.jpg'];
const slideshow = (opacity = 1): Background => ({
  kind: 'slideshow', images: [...IMGS], interval: 42, transition: 'kenburns', transitionDuration: 2.5,
  overlayOpacity: 0.3, overlayBlur: 4, opacity
});
/** The stored background that gives this case's form state (see-through = opacity below 1). */
const bgFor = (c: BackgroundCase) => slideshow(c.form.seeThrough ? 0.8 : 1);
const TYPE_LABEL = { none: 'None', color: 'Colour', image: 'Image', slideshow: 'Slideshow' } as const;
const name = (c: BackgroundCase) => `${c.level} ${JSON.stringify(c.runtime)} ${JSON.stringify(c.form)}`;
const SEE_THROUGH_NOTE = "A see-through tab uses the dashboard's darkness and blur.";

function typeButtons(): string[] {
  return Array.from(document.querySelectorAll('[aria-labelledby="bg-type-label"] button')).map((b) => b.textContent?.trim() ?? '');
}

beforeEach(() => vi.clearAllMocks());

describe('BackgroundSection renders exactly the capability table', () => {
  for (const c of BACKGROUND_CASES) {
    {
      it(name(c), () => {
        const caps = backgroundCapabilities(c.level, c.runtime, c.form);
        render(BackgroundSection, { level: c.level, runtime: c.runtime, background: bgFor(c), onOpenDashboardSettings: () => {} });

        expect(typeButtons()).toEqual(caps.pictureTypes.map((t) => TYPE_LABEL[t]));
        expect(document.getElementById('bg-type-label')?.textContent).toContain(caps.typeLabel);

        const has = (q: () => unknown) => q() !== null;
        expect(has(() => screen.queryByLabelText(/^Rotation interval/)), 'interval').toBe(caps.interval);
        expect(has(() => screen.queryByRole('group', { name: 'Transition effect' })), 'transition picker').toBe(caps.transitionPicker);
        expect(has(() => screen.queryByLabelText(/^Transition duration/)), 'duration').toBe(caps.duration);
        expect(has(() => screen.queryByRole('button', { name: 'Ken Burns' })), 'Ken Burns').toBe(caps.kenBurns);
        expect(has(() => screen.queryByText(/Transition preview/)), 'preview').toBe(caps.transitionPicker);
        expect(has(() => screen.queryByText(/^Overlay darkness/)), 'overlay').toBe(caps.overlay);
        expect(has(() => screen.queryByText(/^Overlay blur/)), 'blur').toBe(caps.overlay);
        expect(has(() => screen.queryByLabelText(/^Background opacity/)), 'opacity').toBe(caps.opacity);
        expect(has(() => screen.queryByText(SEE_THROUGH_NOTE)), 'see-through note').toBe(caps.overlayNote === 'seeThroughTab');

        const folderNote = screen.queryByText(/on this dashboard\. Turn on Moving folder backgrounds in this dashboard's settings \(Edit dashboard › Settings\) to play them\./);
        expect(folderNote !== null, 'folder-animations note').toBe(caps.motionNotes.includes('folderAnimationsOff'));
        expect(screen.queryByRole('button', { name: 'Open dashboard settings' }) !== null, 'settings link').toBe(
          caps.motionNotes.includes('folderAnimationsOff')
        );
        const reducedNote = screen.queryByText(/on this device, because it asks for reduced motion/);
        expect(reducedNote !== null, 'reduced-motion note').toBe(caps.motionNotes.includes('reducedMotion'));

        if (caps.inherit.kind === 'checkbox') {
          expect(screen.getByRole('checkbox', { name: caps.inherit.ownLabel })).toBeInTheDocument();
        } else {
          expect(screen.getByRole('radiogroup', { name: caps.inherit.groupLabel })).toBeInTheDocument();
          expect(screen.getByRole('radio', { name: caps.inherit.inheritLabel })).toBeInTheDocument();
          expect(screen.getByRole('radio', { name: caps.inherit.ownLabel })).toBeInTheDocument();
        }
      });
    }
  }

  // Written out by hand (not derived from the table).
  it('by hand: folder, animations off — the note and the link; no transition, interval, duration or overlay', () => {
    render(BackgroundSection, {
      level: 'folder', runtime: { folderAnimationsOn: false, reducedMotion: false }, background: slideshow(), onOpenDashboardSettings: () => {}
    });
    expect(screen.getByText(/^Backgrounds show as the first background, still, on this dashboard\./)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Open dashboard settings' })).toBeInTheDocument();
    expect(screen.queryByRole('group', { name: 'Transition effect' })).toBeNull();
    expect(screen.queryByLabelText(/^Rotation interval/)).toBeNull();
    expect(screen.queryByLabelText(/^Transition duration/)).toBeNull();
    expect(screen.queryByText(/^Overlay darkness/)).toBeNull();
    expect(screen.getByLabelText(/^Background opacity/)).toBeInTheDocument();
  });

  it('by hand: tab, see-through — the note in place of darkness and blur; motion controls stay', () => {
    render(BackgroundSection, { level: 'tab', runtime: { reducedMotion: false }, background: slideshow(0.6) });
    expect(screen.getByText(SEE_THROUGH_NOTE)).toBeInTheDocument();
    expect(screen.queryByText(/^Overlay darkness/)).toBeNull();
    expect(screen.queryByText(/^Overlay blur/)).toBeNull();
    expect(screen.getByRole('group', { name: 'Transition effect' })).toBeInTheDocument();
  });

  it('by hand: moving the tab opacity slider switches the overlay controls and the note live', async () => {
    const { component } = render(BackgroundSection, { level: 'tab', runtime: { reducedMotion: false }, background: slideshow(1) });
    const slider = screen.getByLabelText(/^Background opacity/);
    expect(screen.getByText(/^Overlay darkness/)).toBeInTheDocument();
    expect(screen.queryByText(SEE_THROUGH_NOTE)).toBeNull();
    await fireEvent.input(slider, { target: { value: '50' } });
    expect(screen.queryByText(/^Overlay darkness/)).toBeNull();
    expect(screen.getByText(SEE_THROUGH_NOTE)).toBeInTheDocument();
    // Saved see-through: the stored darkness and blur are kept exactly.
    const r = (component as unknown as { build(): { ok: boolean; value?: Background } }).build();
    expect(r).toEqual({ ok: true, value: { ...slideshow(), opacity: 0.5 }, entries: [] });
    await fireEvent.input(slider, { target: { value: '100' } });
    expect(screen.getByText(/^Overlay darkness/)).toBeInTheDocument();
    expect(screen.queryByText(SEE_THROUGH_NOTE)).toBeNull();
  });

  it('the settings link calls the host', async () => {
    const onOpenDashboardSettings = vi.fn();
    render(BackgroundSection, {
      level: 'folder', runtime: { folderAnimationsOn: false, reducedMotion: false }, background: slideshow(), onOpenDashboardSettings
    });
    await fireEvent.click(screen.getByRole('button', { name: 'Open dashboard settings' }));
    expect(onOpenDashboardSettings).toHaveBeenCalledTimes(1);
  });

  it('hidden motion controls: the stored values are saved unchanged (no silent loss)', async () => {
    for (const c of BACKGROUND_CASES) {
      const caps = backgroundCapabilities(c.level, c.runtime, c.form);
      if (caps.interval && caps.overlay) continue;
      // Out-of-range stored timing would be clamped by a visible control; hidden, it is kept as is.
      const bg: Background = { ...bgFor(c), interval: 1, transitionDuration: 4.75 };
      const { component, unmount } = render(BackgroundSection, { level: c.level, runtime: c.runtime, background: structuredClone(bg) });
      if (!caps.interval) expect(screen.queryByText(/is outside/)).toBeNull();
      const r = (component as unknown as { build(): { ok: boolean; value?: Background } }).build();
      if (caps.interval) {
        // Visible timing is clamped; only the hidden overlay is checked here.
        expect(r.value, name(c)).toMatchObject({ overlayOpacity: 0.3, overlayBlur: 4 });
      } else {
        expect(r, name(c)).toEqual({ ok: true, value: bg, entries: [] });
      }
      unmount();
    }
  });

  it('a stored transition saves unchanged', () => {
    const { component } = render(BackgroundSection, {
      level: 'dashboard', runtime: { folderAnimationsOn: true, reducedMotion: false }, background: slideshow()
    });
    const r = (component as unknown as { build(): { ok: boolean; value?: Background } }).build();
    expect(r.value).toMatchObject({ transition: 'kenburns' });
  });

  it('switching Image -> Slideshow with motion hidden keeps the stored timing fields', async () => {
    const bg: Background = { kind: 'picture', picture: IMGS[0], interval: 77, transition: 'flip', transitionDuration: 3 };
    // The server's list, searched for "Teal to navy" (the built-in IMGS[1]).
    const api = await import('#lib/utils/api.ts');
    vi.mocked(api.getPictureList).mockImplementation(async (_k, ask = {}) =>
      pictureList(ask.q === 'Teal to navy' ? [pictureRow(IMGS[1], 'Teal to navy', { source: 'presets', entry: { ref: IMGS[1], address: '/presets/dark-gradient.jpg' } })] : []));
    const { component } = render(BackgroundSection, {
      level: 'folder', runtime: { folderAnimationsOn: false, reducedMotion: false }, background: structuredClone(bg)
    });
    await fireEvent.click(screen.getByRole('button', { name: /^Slideshow$/ }));
    expect(screen.queryByLabelText(/^Rotation interval/)).toBeNull();
    // Pick an image so the slideshow can be saved.
    await fireEvent.input(await screen.findByRole('searchbox', { name: 'Search' }), { target: { value: 'Teal to navy' } });
    await fireEvent.click(await screen.findByRole('button', { name: 'Add Teal to navy to the slideshow' }));
    const r = (component as unknown as { build(): { ok: boolean; value?: Background } }).build();
    expect(r.ok).toBe(true);
    expect(r.value).toMatchObject({ kind: 'slideshow', interval: 77, transition: 'flip', transitionDuration: 3, images: [IMGS[1]] });
  });
});

describe('a slideshow: its effects and its backgrounds, in the words on screen', () => {
  const show = (over: Partial<Background> = {}) =>
    render(BackgroundSection, { level: 'dashboard', runtime: { folderAnimationsOn: true, reducedMotion: false }, background: { ...slideshow(), ...over } as Background });
  const preview = () => screen.getByText(/^\s*Transition preview/).textContent?.trim();

  it("the preview names the effect as its button does, never by HOPS's own name for it", async () => {
    show({ transition: 'fade-black' });
    expect(preview()).toBe('Transition preview (Fade black)');
    const names = within(screen.getByRole('group', { name: 'Transition effect' })).getAllByRole('button').map((b) => b.textContent?.trim() ?? '');
    expect(names).toEqual([
      'Crossfade', 'Slide', 'Slide up', 'Slide down', 'Zoom in', 'Zoom out', 'Fade black', 'Blur', 'Flip', 'Swirl', 'Wipe', 'Curtain',
      'Circle', 'Diamond', 'Dissolve', 'Flash', 'Glitch', 'Ken Burns', 'Instant', 'Random'
    ]);
    for (const name of ['Ken Burns', 'Instant']) {
      await fireEvent.click(screen.getByRole('button', { name }));
      expect(preview()).toBe(`Transition preview (${name})`);
    }
    await fireEvent.click(screen.getByRole('button', { name: 'Random' }));
    const now = /^Transition preview \(Random → (.+)\)$/.exec(preview() ?? '')?.[1];
    expect(names).toContain(now);
  });

  it('a background no longer in HOPS never shows its inner name, not even on hover', () => {
    show({ images: [IMGS[0], 'yours:404'] });
    expect(screen.getByText("Can't be used").getAttribute('title')).toBeNull();
    expect(document.body.innerHTML).not.toContain('yours:404');
  });

  it('with none chosen yet, it points to every background below, yours too', () => {
    show({ images: [] });
    expect(screen.getByText('No backgrounds chosen yet. Click Add to slideshow on the ones you want below.')).toBeTruthy();
  });

  // The × is how a background leaves the slideshow, and the refusal names it: it shows without a mouse over the picture,
  // so the keyboard (its focus ring is part of it) and a touch screen find it.
  it('the × on each background always shows', () => {
    show();
    expect(screen.getAllByRole('button', { name: /^Remove background \d$/ })).toHaveLength(2);
    const css = readFileSync(resolve(process.cwd(), 'src/lib/components/admin/BackgroundSection.svelte'), 'utf8').split('<style')[1] ?? '';
    const rule = /\.remove-btn\s*\{([^}]*)\}/.exec(css)?.[1];
    expect(rule).toBeDefined();
    expect(rule).not.toMatch(/opacity|visibility|display/);
  });
});

describe('BackgroundSection links to Settings › Backgrounds (Task 45)', () => {
  it('the gallery says where categories are managed, as plain text: no link to leave the edit by (Task 123)', () => {
    render(BackgroundSection, { level: 'dashboard', runtime: BACKGROUND_CASES[0].runtime, background: { kind: 'picture', picture: IMGS[0] } });
    const line = document.querySelector('[data-manage-link="backgrounds"]')!;
    expect(line.textContent!.trim()).toBe('Categories are managed in Settings › Backgrounds › Manage categories.');
    expect(line.querySelector('a')).toBeNull();
    expect(screen.queryByRole('link', { name: /Settings › Backgrounds/ })).toBeNull();
    // The largest-upload line is plain text in the picker too (opened while editing).
    expect(screen.getByTestId('upload-limit').querySelector('a')).toBeNull();
    expect(screen.getByTestId('upload-limit').textContent).toContain('Settings › Global settings › Uploads');
  });
});

// Consistency P1: a picker chooses, uploads and deletes its own backgrounds; categories are managed in
// Settings › Backgrounds, through the shared link under the Category drop-down.
describe("the picker's categories", () => {
  it('no category choice for uploads and no Add a category (Tasks 90, 95): one line says uploads go into Uploads and Edit… moves one; rename and delete are on Settings only, through the manage link under Category', async () => {
    render(BackgroundSection, { level: 'tab', runtime: { reducedMotion: false }, background: slideshow(1) });
    const select = await screen.findByLabelText('Category');
    expect(document.querySelectorAll('[data-category-add-form]')).toHaveLength(0);
    expect(screen.queryByText('Add a category')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Add category' })).toBeNull();
    expect(within(screen.getByRole('group', { name: 'Background actions' })).queryByRole('combobox')).toBeNull();
    expect(screen.queryByRole('button', { name: /^Rename/ })).toBeNull();
    expect(screen.queryByRole('button', { name: /Delete category/ })).toBeNull();
    const link = document.querySelector('[data-manage-link="backgrounds"]')!;
    expect(link).toBeTruthy();
    expect(select.compareDocumentPosition(link) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    // The same line as Settings › Backgrounds (one shared uploadsHint, Task 95).
    const hint = screen.getByTestId('upload-hint');
    expect(hint.textContent).toBe('Uploads go into Uploads in Settings › Backgrounds. To move one, open Settings › Backgrounds and use its Edit…');
    expect(screen.getAllByText(PICTURE_RIGHTS_HINT)).toHaveLength(1);
    expect(screen.getByTestId('picture-rights-hint').textContent).toBe(PICTURE_RIGHTS_HINT);
  });

  it('an upload in the picker goes into Uploads (no category is sent: the server\'s door), whatever the Category filter shows', async () => {
    const api = await import('#lib/utils/api.ts');
    vi.mocked(api.getPictureList).mockResolvedValue(pictureList([], { categories: [listCategory('uploaded', 'Uploads'), listCategory('yours:4', 'Garden', 3)] }));
    vi.mocked(api.uploadPicture).mockResolvedValue({ entry: { ref: 'yours:9', name: 'sky', address: '/pictures/n1.png' }, reused: false });
    render(BackgroundSection, { level: 'tab', runtime: { reducedMotion: false }, background: slideshow(1) });
    const select = (await screen.findByLabelText('Category')) as HTMLSelectElement;
    await waitFor(() => expect(select.querySelector('option[value="yours:4"]')).toBeTruthy());
    await fireEvent.change(select, { target: { value: 'yours:4' } });
    const input = screen.getByLabelText('Choose backgrounds to upload') as HTMLInputElement;
    await waitFor(() => expect(input.disabled).toBe(false));
    const f = new File([new Uint8Array([137, 80, 78, 71])], 'sky.png', { type: 'image/png' });
    Object.defineProperty(input, 'files', { value: [f], configurable: true });
    await fireEvent.change(input);
    await waitFor(() => expect(api.uploadPicture).toHaveBeenCalledWith('background', f, { tileName: '' }));
  });

  describe('every option says what it does, in one hint style', () => {
    const hintOf = (id: string) => document.getElementById(id);
    for (const level of ['dashboard', 'tab', 'folder'] as const) {
      it(`${level}: fit, opacity, overlay, interval, transition and duration each have a .hint`, () => {
        render(BackgroundSection, { level, runtime: { reducedMotion: false, folderAnimationsOn: true }, background: slideshow(1) });
        const want: Record<string, string> = {
          'image-fit-hint': BACKGROUND_HINTS.fit.cover,
          'bg-opacity-hint': `Lower lets what is behind this ${level} show through.`,
          'interval-hint': BACKGROUND_HINTS.interval(5, 3600),
          'transition-effect-hint': BACKGROUND_HINTS.transition,
          'transitionDuration-hint': BACKGROUND_HINTS.duration
        };
        if (level !== 'folder') {
          want['bg-overlay-darkness-hint'] = BACKGROUND_HINTS.overlayDarkness;
          want['bg-overlay-blur-hint'] = BACKGROUND_HINTS.overlayBlur;
        }
        for (const [id, text] of Object.entries(want)) {
          const el = hintOf(id);
          expect(el, id).not.toBeNull();
          expect(el!.textContent).toBe(text);
          // One shared class on one element kind: the app.css hint.
          expect(el!.tagName, id).toBe('P');
          expect(el!.classList.contains('hint'), id).toBe(true);
        }
      });
    }

    it('the fit hint follows the chosen fit', async () => {
      render(BackgroundSection, { level: 'dashboard', runtime: { reducedMotion: false }, background: slideshow(1) });
      await fireEvent.click(within(screen.getByRole('group', { name: 'Background fit' })).getByText('Contain'));
      expect(hintOf('image-fit-hint')!.textContent).toBe(BACKGROUND_HINTS.fit.contain);
      await fireEvent.click(within(screen.getByRole('group', { name: 'Background fit' })).getByText('Fill'));
      expect(hintOf('image-fit-hint')!.textContent).toBe(BACKGROUND_HINTS.fit.fill);
    });
  });
});

// B1 (owner, 2026-11-30: "Allow it, with sliders"): a colour background has the overlay darkness and blur too, at
// the levels that have them (not folders), and writes them when moved.
describe('a colour background shows the overlay darkness and blur (B1)', () => {
  for (const level of ['dashboard', 'tab'] as const) {
    it(`${level}: both sliders show, and moving one writes it`, async () => {
      const { component } = render(BackgroundSection, { level, runtime: { reducedMotion: false }, background: { kind: 'colour', color: '#123456' } });
      expect(screen.getByText(/^Overlay darkness/)).toBeInTheDocument();
      expect(screen.getByText(/^Overlay blur/)).toBeInTheDocument();
      await fireEvent.input(screen.getByLabelText(/^Overlay darkness/), { target: { value: '40' } });
      const r = (component as unknown as { build(): { ok: boolean; value?: Background } }).build();
      expect(r).toEqual({ ok: true, value: { kind: 'colour', color: '#123456', overlayOpacity: 0.4 }, entries: [] });
    });
  }
  it('folder: none (one overlay, at the canvas)', () => {
    render(BackgroundSection, { level: 'folder', runtime: { reducedMotion: false, folderAnimationsOn: true }, background: { kind: 'colour', color: '#123456' } });
    expect(screen.queryByText(/^Overlay darkness/)).toBeNull();
  });
});

describe('which choice is on is said, not only coloured (R10)', () => {
  it('Type, Background fit and Transition effect: the chosen button alone is pressed, and it follows a click', async () => {
    render(BackgroundSection, { level: 'dashboard', runtime: BACKGROUND_CASES[0].runtime, background: slideshow(), onOpenDashboardSettings: () => {} });
    const pressed = (group: string) => within(screen.getByRole('group', { name: group })).getAllByRole('button')
      .filter((b) => { expect(b).toHaveAttribute('aria-pressed'); return b.getAttribute('aria-pressed') === 'true'; }).map((b) => b.textContent?.trim());
    const type = document.getElementById('bg-type-label')!.textContent!.trim();
    expect(pressed(type)).toEqual(['Slideshow']);
    expect(pressed('Transition effect')).toEqual(['Ken Burns']);
    expect(pressed('Background fit')).toHaveLength(1);
    await fireEvent.click(screen.getByRole('button', { name: 'Zoom out' }));
    expect(pressed('Transition effect')).toEqual(['Zoom out']);
  });
});
