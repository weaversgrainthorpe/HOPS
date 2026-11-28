// Rework phase 1.2: the generated lists are exactly the hand-typed copies they replace (same values,
// same order). Run before each old copy is deleted; deleted with them once every import is the
// generated one (no behaviour change).
import { describe, it, expect } from 'vitest';
import * as L from './lists';
import * as G from './layout';
import * as B from './backgrounds';
import * as S from './settings';
import * as X from './secrets';
import * as D from './discoveryCategories';
import * as geometry from '$lib/layout/geometry';
import * as bounds from '$lib/editor/bounds';
import { MAX_TILES_LIMIT } from '$lib/types/layout';
import type { FolderNode, ItemSize, FolderShape, TabPosition, NoteShape, NotePin, PinMetal, NoteTape, NoteTail, NotePinAt, NoteFold } from '$lib/types/layout';
import type { Entry, Background } from '$lib/types';
import type { TransitionName } from '$lib/components/background/backgroundTransitions';
import type { TextColorMode } from '$lib/utils/colorContrast';
import type { ItemSizing } from '$lib/layout/inPlace';
import { ICON_NAME_SETS } from '$lib/icons/iconSets';
import { BACKGROUND_PRESETS, BACKGROUND_CATEGORIES } from '$lib/constants/backgrounds';
import * as secrets from '$lib/utils/urlSecrets';
import { DOMAIN_HELP } from '$lib/settings/domainLinks';
import { UPGRADE_KIND_PREFIX, backupKindWords } from '$lib/utils/backupRetention';
import { BUILTIN_DISCOVERY_CATEGORIES } from '../../test/discoveryCategoryFixture';
import registry from '../../../../backend/internal/settings/testdata/setting_keys.json';

// The generated types are the old hand-typed unions, both ways (svelte-check fails otherwise).
type Same<A, B> = [A] extends [B] ? ([B] extends [A] ? true : false) : false;
const typesMatch: [
  Same<L.ItemSize, ItemSize>, Same<L.FolderShape, FolderShape>, Same<L.TabPosition, TabPosition>,
  Same<L.NoteShape, NoteShape>, Same<L.NotePin, NotePin>, Same<L.PinMetal, PinMetal>, Same<L.NoteTape, NoteTape>,
  Same<L.NoteTail, NoteTail>, Same<L.NotePinAt, NotePinAt>, Same<L.NoteFold, NoteFold>,
  Same<L.TextColorMode, TextColorMode>, Same<L.ItemSizing, ItemSizing>,
  Same<L.FolderMinimisedIcon, NonNullable<FolderNode['minimisedIcon']>>,
  Same<L.OpenMode, Entry['openMode']>, Same<L.BackgroundFit, NonNullable<Background['fit']>>,
  Same<L.TransitionName, TransitionName>, Same<L.TransitionName, NonNullable<Background['transition']>>
] = [true, true, true, true, true, true, true, true, true, true, true, true, true, true, true, true, true];

describe('the generated lists equal the hand-typed copies they replace', () => {
  it('types', () => expect(typesMatch.every(Boolean)).toBe(true));

  it('layout lists, in the same order', () => {
    expect(L.ITEM_SIZES).toEqual(geometry.ITEM_SIZES);
    expect(L.FOLDER_SHAPES).toEqual(geometry.FOLDER_SHAPES);
    expect(L.TAB_POSITIONS).toEqual(geometry.TAB_POSITIONS);
    expect(L.SHAPE_CREATED).toBe(geometry.SHAPE_CREATED);
    expect(L.NOTE_SHAPES).toEqual(geometry.NOTE_SHAPES);
    expect(L.NOTE_PINS).toEqual(geometry.NOTE_PINS);
    expect(L.PIN_METALS).toEqual(geometry.PIN_METALS);
    expect(L.NOTE_TAPES).toEqual(geometry.NOTE_TAPES);
    expect(L.NOTE_TAILS).toEqual(geometry.NOTE_TAILS);
    expect(L.NOTE_PIN_ATS).toEqual(geometry.NOTE_PIN_ATS);
    expect(L.NOTE_FOLDS).toEqual(geometry.NOTE_FOLDS);
  });

  it('lists that were only types: the same values', () => {
    expect([...L.TEXT_COLOURS].sort()).toEqual(['auto', 'dark', 'light']);
    expect([...L.FOLDER_ITEM_SIZINGS].sort()).toEqual(['one', 'own']);
    expect([...L.FOLDER_MINIMISED_ICONS].sort()).toEqual(['contents', 'contents9', 'own']);
    expect([...L.OPEN_MODES].sort()).toEqual(['iframe', 'newtab', 'popup', 'sametab']);
    expect([...L.BACKGROUND_FITS].sort()).toEqual(['contain', 'cover', 'fill']);
    // The old union's order (types/index.ts Background.transition and backgroundTransitions.ts).
    expect(L.BACKGROUND_TRANSITIONS).toEqual(['crossfade', 'slide', 'slide-up', 'slide-down', 'zoom', 'zoom-out', 'fade-black', 'blur',
      'flip', 'swirl', 'wipe', 'curtain', 'circle', 'diamond', 'dissolve', 'flash', 'glitch', 'kenburns', 'none', 'random']);
  });

  it('layout numbers and limits', () => {
    expect(G.ROOT_COLUMNS).toBe(geometry.ROOT_COLUMNS);
    expect(G.LAYOUT_VERSION).toBe(geometry.LAYOUT_VERSION);
    expect(G.PHONE_BREAKPOINT_PX).toBe(geometry.PHONE_BREAKPOINT_PX);
    for (const s of geometry.ITEM_SIZES) expect(G.SIZE_SPANS[s]).toBe(geometry.sizeSpan(s));
    expect(Object.keys(G.SIZE_SPANS)).toEqual([...geometry.ITEM_SIZES]);
    expect(G.FOLDER_TITLE_PX).toBe(geometry.FOLDER_CHROME.titlePx);
    expect(G.FOLDER_TAB_PX).toBe(geometry.FOLDER_CHROME.tabPx);
    expect(G.FOLDER_PAD_BORDER_PX).toBe(geometry.FOLDER_CHROME.padXPx);
    expect(G.FOLDER_PAD_BORDER_PX).toBe(geometry.FOLDER_CHROME.padYPx);
    expect(G.PAGE_BAR_PX).toBe(geometry.PAGE_BAR_PX);
    expect(G.MIN_GRID_CELL_PX).toBe(geometry.MIN_GRID_CELL_PX);
    expect(G.REFERENCE_CELL_PX).toBe(geometry.REFERENCE_CELL_PX);
    expect(G.MIN_HEIGHT_CHROME_CELLS).toBe(geometry.MIN_HEIGHT_CHROME_CELLS);
    expect(G.NESTED_CHROME_CELLS).toBe(geometry.NESTED_CHROME_CELLS);
    expect(G.NESTED_BAR_MIN_CELLS).toBe(geometry.NESTED_BAR_MIN_CELLS);
    expect(G.MAX_TILES_LIMIT).toBe(MAX_TILES_LIMIT);
    expect(G.MAX_DASHBOARD_NODES).toBe(bounds.MAX_DASHBOARD_NODES);
    expect(G.MAX_NESTING_DEPTH).toBe(bounds.MAX_NESTING_DEPTH);
    expect(G.MAX_TABS).toBe(bounds.MAX_TABS);
  });

  it('icon sets', () => expect(L.ICON_NAME_SETS).toEqual(ICON_NAME_SETS));

  it('the 96 built-in backgrounds and the 12 categories, entry for entry', () => {
    expect(B.BACKGROUND_PRESETS).toHaveLength(96);
    expect(B.BACKGROUND_PRESETS).toEqual(BACKGROUND_PRESETS);
    expect(B.BACKGROUND_CATEGORIES).toHaveLength(12);
    expect(B.BACKGROUND_CATEGORIES).toEqual(BACKGROUND_CATEGORIES);
  });

  it('the secret-parameter lists', () => {
    expect(X.SENSITIVE_PARTS).toEqual(secrets.SENSITIVE_PARTS);
    expect(X.SENSITIVE_SUFFIXES).toEqual(secrets.SENSITIVE_SUFFIXES);
    expect(X.SENSITIVE_WORDS).toEqual(secrets.SENSITIVE_WORDS);
    expect(X.SENSITIVE_PARAMS).toEqual(secrets.SENSITIVE_PARAMS);
    expect(X.SENSITIVE_LAST_WORDS).toEqual(secrets.SENSITIVE_LAST_WORDS);
  });

  it('settings: every key, in order, and Your domain help is the server description', () => {
    expect(S.SETTING_KEYS).toEqual(registry.keys);
    expect(S.settingDefinition('discovery.domain')?.description).toBe(DOMAIN_HELP);
  });

  it('backup reasons: the same names, the same words', () => {
    expect(L.BACKUP_REASONS.upgradePrefix).toBe(UPGRADE_KIND_PREFIX);
    const old = ['startup', 'pre-config-update', 'uploaded', 'pre-restore', 'pre-factory-reset', 'pre-v3-migration', 'pre-3.2-upgrade', 'manual'];
    const gen = Object.entries(L.BACKUP_REASONS).filter(([k]) => k !== 'upgradePrefix').map(([, v]) => v);
    expect([...gen].sort()).toEqual([...old].sort());
    // 'manual' has no case of its own ("You made it", as any other typed reason); the rest each have words.
    for (const r of old) expect(backupKindWords(r)).not.toBe('Other');
  });

  it("discovery's built-in categories", () => {
    expect(D.BUILTIN_DISCOVERY_CATEGORY_ROWS.map((r) => [...r])).toEqual(BUILTIN_DISCOVERY_CATEGORIES.map((c) => [c.slug, c.name, c.icon]));
  });
});
