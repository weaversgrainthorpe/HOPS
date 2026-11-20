import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, within } from '@testing-library/svelte';
import BackgroundSection from './BackgroundSection.svelte';
import {
  backgroundCapabilities,
  BACKGROUND_CASES,
  BACKGROUND_HINTS,
  type BackgroundCase
} from '$lib/components/background/backgroundCapabilities';
import type { Background } from '$lib/types';

// The dialog renders ONLY from the capability table. For every level x context x form
// state the controls on screen are exactly the ones the table lists — no control without an
// effect. (The table's own values are pinned by hand in backgroundCapabilities.test.ts; a few are
// also written out by hand below.)
vi.mock('$lib/utils/api', async (orig) => ({
  ...(await orig<object>()),
  getBackgrounds: vi.fn().mockResolvedValue({ categories: [], images: [] }),
  uploadBackground: vi.fn(),
  deleteBackground: vi.fn(),
  getBackgroundUsage: vi.fn().mockResolvedValue({ uses: {}, files: {} }),
  createBackgroundCategory: vi.fn()
}));

const IMGS = ['/presets/network-grid.jpg', '/presets/dark-gradient.jpg'];
const slideshow = (opacity = 1): Background => ({
  type: 'slideshow', images: [...IMGS], interval: 42, transition: 'kenburns', transitionDuration: 2.5,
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
        expect(has(() => screen.queryByLabelText(/^(Background|Picture) opacity/)), 'opacity').toBe(caps.opacity);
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
    expect(screen.getByText(/^Pictures show as the first image, still, on this dashboard\./)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Open dashboard settings' })).toBeInTheDocument();
    expect(screen.queryByRole('group', { name: 'Transition effect' })).toBeNull();
    expect(screen.queryByLabelText(/^Rotation interval/)).toBeNull();
    expect(screen.queryByLabelText(/^Transition duration/)).toBeNull();
    expect(screen.queryByText(/^Overlay darkness/)).toBeNull();
    expect(screen.getByLabelText(/^(Background|Picture) opacity/)).toBeInTheDocument();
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
    const slider = screen.getByLabelText(/^(Background|Picture) opacity/);
    expect(screen.getByText(/^Overlay darkness/)).toBeInTheDocument();
    expect(screen.queryByText(SEE_THROUGH_NOTE)).toBeNull();
    await fireEvent.input(slider, { target: { value: '50' } });
    expect(screen.queryByText(/^Overlay darkness/)).toBeNull();
    expect(screen.getByText(SEE_THROUGH_NOTE)).toBeInTheDocument();
    // Saved see-through: the stored darkness and blur are kept exactly.
    const r = (component as unknown as { build(): { ok: boolean; value?: Background } }).build();
    expect(r).toEqual({ ok: true, value: { ...slideshow(), opacity: 0.5 } });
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
      const bg: Background = { ...bgFor(c), interval: 1, transitionDuration: 99 };
      const { component, unmount } = render(BackgroundSection, { level: c.level, runtime: c.runtime, background: structuredClone(bg) });
      if (!caps.interval) expect(screen.queryByText(/is outside/)).toBeNull();
      const r = (component as unknown as { build(): { ok: boolean; value?: Background } }).build();
      if (caps.interval) {
        // Visible timing is clamped; only the hidden overlay is checked here.
        expect(r.value, name(c)).toMatchObject({ overlayOpacity: 0.3, overlayBlur: 4 });
      } else {
        expect(r, name(c)).toEqual({ ok: true, value: bg });
      }
      unmount();
    }
  });

  it('the old name "fade" (3.0.0 Sample) is shown as Crossfade with no note, and saved as crossfade', async () => {
    const bg: Background = { ...slideshow(), transition: 'fade' as Background['transition'] };
    const { component } = render(BackgroundSection, {
      level: 'dashboard', runtime: { folderAnimationsOn: true, reducedMotion: false }, background: structuredClone(bg)
    });
    expect(screen.getByRole('button', { name: 'Crossfade' }).classList.contains('active')).toBe(true);
    expect(screen.queryByText(/isn't one HOPS knows/)).toBeNull();
    const r = (component as unknown as { build(): { ok: boolean; value?: Background } }).build();
    expect(r.value).toMatchObject({ transition: 'crossfade' });
  });

  it('an unknown stored transition is shown as Crossfade, said so, and saved as crossfade', async () => {
    const bg: Background = { ...slideshow(), transition: 'sparkle' as Background['transition'] };
    const { component } = render(BackgroundSection, {
      level: 'dashboard', runtime: { folderAnimationsOn: true, reducedMotion: false }, background: structuredClone(bg)
    });
    expect(screen.getByRole('button', { name: 'Crossfade' }).classList.contains('active')).toBe(true);
    expect(screen.getByText(/The stored transition \("sparkle"\) isn't one HOPS knows/)).toBeTruthy();
    const r = (component as unknown as { build(): { ok: boolean; value?: Background } }).build();
    expect(r.value).toMatchObject({ transition: 'crossfade' });
  });

  it('a known stored transition shows no note and saves unchanged', () => {
    const { component } = render(BackgroundSection, {
      level: 'dashboard', runtime: { folderAnimationsOn: true, reducedMotion: false }, background: slideshow()
    });
    expect(screen.queryByText(/isn't one HOPS knows/)).toBeNull();
    const r = (component as unknown as { build(): { ok: boolean; value?: Background } }).build();
    expect(r.value).toMatchObject({ transition: 'kenburns' });
  });

  it('switching Image -> Slideshow with motion hidden keeps the stored timing fields', async () => {
    const bg: Background = { type: 'image', value: IMGS[0], interval: 77, transition: 'flip', transitionDuration: 3 };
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
    expect(r.value).toMatchObject({ type: 'slideshow', interval: 77, transition: 'flip', transitionDuration: 3, images: [IMGS[1]] });
  });
});

describe('BackgroundSection links to Settings › Backgrounds (Task 45)', () => {
  it('the gallery offers "Manage your backgrounds in Settings › Backgrounds", in a new browser tab', () => {
    render(BackgroundSection, { level: 'dashboard', runtime: BACKGROUND_CASES[0].runtime, background: { type: 'image', value: IMGS[0] } });
    const link = screen.getByRole('link', { name: 'Manage your backgrounds in Settings › Backgrounds' });
    expect(link.getAttribute('href')).toBe('/settings/backgrounds');
    expect(link.getAttribute('target')).toBe('_blank');
  });
});

// Consistency P1: a picker chooses, uploads and deletes its own pictures; categories are managed in
// Settings › Backgrounds, through the shared link under the Category drop-down.
describe("the picker's categories", () => {
  it('no Upload into and no Add a category (Task 90): one line says uploads go into Uploads; rename and delete are on Settings only, through the manage link under Category', async () => {
    render(BackgroundSection, { level: 'tab', runtime: { reducedMotion: false }, background: slideshow(1) });
    const select = await screen.findByLabelText('Category');
    expect(document.querySelectorAll('[data-category-add-form]')).toHaveLength(0);
    expect(screen.queryByText('Add a category')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Add category' })).toBeNull();
    expect(screen.queryByLabelText('Upload into')).toBeNull();
    expect(screen.queryByRole('button', { name: /^Rename/ })).toBeNull();
    expect(screen.queryByRole('button', { name: /Delete category/ })).toBeNull();
    const link = document.querySelector('[data-manage-link="backgrounds"]')!;
    expect(link).toBeTruthy();
    expect(select.compareDocumentPosition(link) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const hint = screen.getByTestId('picker-upload-hint');
    expect(hint.textContent).toBe('Uploads go into Backgrounds › Uploads. Sort them in Settings › Backgrounds.');
    const sort = within(hint).getByRole('link', { name: 'Settings › Backgrounds' });
    expect(sort.getAttribute('href')).toBe('/settings/backgrounds');
    expect(sort.getAttribute('target')).toBe('_blank');
  });

  it('an upload in the picker goes into Uploads (category "uploaded"), whatever the Category filter shows', async () => {
    const api = await import('$lib/utils/api');
    vi.mocked(api.getBackgrounds).mockResolvedValue({
      categories: [{ id: 'uploaded', name: 'Uploads', icon: 'mdi:upload' }, { id: 'mine', name: 'Garden', icon: '' }],
      images: []
    });
    vi.mocked(api.uploadBackground).mockResolvedValue({ id: 'n1', url: '/backgrounds/n1.png', name: 'sky', category: 'uploaded' } as never);
    render(BackgroundSection, { level: 'tab', runtime: { reducedMotion: false }, background: slideshow(1) });
    const select = (await screen.findByLabelText('Category')) as HTMLSelectElement;
    await waitFor(() => expect(select.querySelector('option[value="mine"]')).toBeTruthy());
    await fireEvent.change(select, { target: { value: 'mine' } });
    const input = screen.getByLabelText('Choose background pictures to upload') as HTMLInputElement;
    await waitFor(() => expect(input.disabled).toBe(false));
    const f = new File([new Uint8Array([137, 80, 78, 71])], 'sky.png', { type: 'image/png' });
    Object.defineProperty(input, 'files', { value: [f], configurable: true });
    await fireEvent.change(input);
    await waitFor(() => expect(api.uploadBackground).toHaveBeenCalledWith(f, 'uploaded'));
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
      await fireEvent.click(within(screen.getByRole('group', { name: 'Image fit' })).getByText('Contain'));
      expect(hintOf('image-fit-hint')!.textContent).toBe(BACKGROUND_HINTS.fit.contain);
      await fireEvent.click(within(screen.getByRole('group', { name: 'Image fit' })).getByText('Fill'));
      expect(hintOf('image-fit-hint')!.textContent).toBe(BACKGROUND_HINTS.fit.fill);
    });
  });
});
