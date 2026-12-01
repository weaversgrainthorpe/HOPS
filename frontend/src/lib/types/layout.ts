import type { Background, Entry } from './index';
import type { DateStyle } from '$lib/utils/dateTime';
import type { DashSettings, PictureEntry } from '$lib/generated/wire';
import type { FolderMinimisedIcon, ItemKind, ItemSize, FolderShape, TextColorMode, ItemSizing, TabPosition } from '$lib/generated/lists';

/*
 * The choice lists' types are generated from the server's Go lists ($lib/generated/lists.ts): the
 * server refuses any other value.
 *  - ItemSize: the five square item sizes, smallest first (geometry.ITEM_SIZES): Small 2 x 2 cells,
 *    Small+ 3 x 3, Medium 4 x 4, Medium+ 6 x 6, Large 8 x 8 (geometry.sizeSpan).
 *  - FolderShape: a folder's look: Rounded, Simple tab, or one of the five real-folder looks; only ever
 *    one of these names, never markup.
 *  - NoteShape: a note tile's look (Task 108): Rounded (stored as `plain`, Task 134: the Rounded
 *    folder's box; the default; missing = Rounded), Speech bubble, Thought bubble, Sticky note, Pinned
 *    note, Taped note or Index card; a shape on any other tile is refused too.
 *  - NotePin: a Pinned note's pin (Task 111): Push pin (the default; missing = push), Round pin, Flat pin
 *    or Thumbtack; PinMetal: a Thumbtack's metal, Brass (the default) or Silver; NoteTape: where a Taped
 *    note's tape goes, Top (the default), Top corners or All corners.
 *  - NoteTail: where a Speech bubble's tail, or a Thought bubble's trailing bubbles, sit (Task 139): Left
 *    (the default), Centre or Right; NotePinAt: where a Pinned note's pin goes along its top, Centre (the
 *    default), Left or Right; NoteFold: which bottom corner of a Sticky note is folded, Right (the
 *    default) or Left.
 *  - TabPosition: where a tab shape's tab sits. Missing = left.
 */
export type {
  ItemSize, FolderShape, NoteShape, NotePin, PinMetal, NoteTape, NoteTail, NotePinAt, NoteFold, TabPosition
} from '$lib/generated/lists';

/** A box on a tab's grid, in cells (a folder's stored open box; any item's box as the layout code works it out). */
export interface Placement {
  x: number;
  y: number;
  w: number;
  h: number;
}

/**
 * Where a tile sits on a tab, as the server sends it: its top-left cell. A tile's box is its Size's square
 * (geometry.boxOf), so it has no width or height of its own, except a wide note (Task 108), whose own box it is.
 */
export interface TilePlacement {
  x: number;
  y: number;
  w?: number;
  h?: number;
}


/** A tile's kind, as the server sends it (every item kind but a folder): a link, a note or a script tile. */
export type TileKind = Exclude<ItemKind, 'folder'>;

export interface TileNode extends Entry {
  /**
   * On a tab only: its top-left cell (its box is its Size's square; a wide note, Task 108, has its own width and
   * height, its height following its text); a tile inside a folder has none.
   */
  placement?: TilePlacement;
}

export interface FolderNode {
  kind: 'folder';
  id: string;
  name: string;
  /** Optional text about the folder (the server checks it is text, as a tile's). Missing = none. */
  description?: string;
  /** Its icon pointer, as the server sends it (iconPointer.ts): absent = none, "none", a built-in's key or "yours:<id>". */
  icon?: string;
  iconBgColor?: string;
  color?: string;
  opacity?: number;
  /** 0–1 opacity of its name (default 1), as a tile's; clamped when rendered. */
  textOpacity?: number;
  /** 0–1 opacity of its own icon and its backing (default 1), as a tile's; clamped when rendered. */
  iconOpacity?: number;
  /** Auto (the one rule: the more readable of white and black), Light or Dark. Missing = Auto. */
  textColor?: TextColorMode;
  /** Its size when closed: its square, on a tab and inside a folder whose items are each at their own size. */
  size?: ItemSize;
  /** On a tab only (its open box); a folder inside a folder has none. */
  placement?: Placement;
  /** Its own part, as the server sends it (FolderPart). */
  folder: FolderPart;
}

/**
 * A folder's own part: the generated wire Folder ($lib/generated/wire), its items held as this page's nodes.
 */
export interface FolderPart {
  /** Open (expanded) or closed (minimised). */
  open: boolean;
  /** The size every item inside it shows at when its itemSizing is 'one'. Missing = Medium. */
  contentSize?: ItemSize;
  /**
   * How its items are sized when it is open: 'own' each at its own size, 'one' all at contentSize.
   * Missing = 'one' (every 3.1 folder); a folder made in HOPS is written 'own' (inPlace.itemSizingOf).
   */
  itemSizing?: ItemSizing;
  /**
   * A folder inside a folder: the most of its own tiles it shows per page when open, `cols` × `rows`,
   * counted in its tile size (its contentSize when itemSizing is 'one', Medium when 'own'). Fewer
   * contents draw it smaller; more page. Missing = 4 × 3 (DEFAULT_MAX_TILES). Each is a whole number
   * 1–12 (MAX_TILES_LIMIT; the server refuses anything else). A folder on the tab keeps its placement
   * and ignores this.
   */
  maxTiles?: MaxTiles;
  /** Missing = Rounded (an unknown stored value also draws Rounded, with an edit-mode note). */
  shape?: FolderShape;
  /** Tab shapes only; missing = left. */
  tabPosition?: TabPosition;
  /** What it shows when closed: its items' icons 2 × 2 ('contents') or 3 × 3 ('contents9'), or a folder icon ('own': its own icon, else a plain folder icon). Missing = 'contents'. */
  minimisedIcon?: FolderMinimisedIcon;
  showTitle: boolean;
  /** Stops the status checks of every tile inside it (decision 7). */
  stopsStatusChecks: boolean;
  /** Folder background; missing = none of its own. */
  background?: Background;
  /** Its tiles and folders, in order (no placements). */
  items: LayoutNode[];
}

export type LayoutNode = TileNode | FolderNode;

/** A folder inside a folder's maximum, in its own tiles (FolderNode.maxTiles). */
export interface MaxTiles { cols: number; rows: number }
/** The maximum of a folder inside a folder that stores none (R4). */
export const DEFAULT_MAX_TILES: Readonly<MaxTiles> = { cols: 4, rows: 3 };
/** The most columns and rows a maxTiles may ask for (generated from configdoc.MaxTilesLimit). */
export { MAX_TILES_LIMIT } from '$lib/generated/layout';

/** A node that sits on a tab: it has a placement (geometry.isPlaced is the runtime guard). */
export type PlacedNode = (TileNode & { placement: TilePlacement }) | (FolderNode & { placement: Placement });

export interface LayoutTab {
  id: string;
  name: string;
  /** Its icon pointer, as the server sends it (iconPointer.ts): absent = none. */
  icon?: string;
  /** Tab background; missing or inherit form = the dashboard's shows. */
  background?: Background;
  /** Stops the status checks of every tile on it (decision 7). Absent = no. */
  stopsStatusChecks?: boolean;
  /** Its tiles and folders, in order, each placed on the tab's 48-column grid (ROOT_COLUMNS). */
  items: LayoutNode[];
  [k: string]: unknown;
}

export interface LayoutDashboard {
  id: string;
  name: string;
  path: string;
  revision: number;
  /** Set by the server on a dashboard of the signed-out view: never saved back (saveDashboardV3 refuses it). */
  signedOutView?: boolean;
  /** Display position among the dashboards (PUT /api/dashboards/order). */
  position: number;
  /**
   * Admin only (the dashboard dialog's Settings): the server sends it to a signed-in admin only, so
   * a viewer's config never holds it. Missing = off (stored only when on).
   */
  adminOnly?: boolean;
  /** The icons its items and tabs point at, as the server sent them (drawn from; never sent back). */
  icons?: PictureEntry[];
  /** The background pictures its levels point at, as the server sent them (drawn from; never sent back). */
  backgrounds?: PictureEntry[];
  /** Dashboard background; missing or inherit form = the global one. */
  background?: Background;
  /** The dashboard's own settings: each absent = follow the global setting (statusChecksEnabled: absent or false, decision 7). */
  settings?: DashSettings;
  /**
   * New item size (the dashboard dialog's Settings): the size of tiles and folders added from now on.
   * Missing = Medium. Existing items, duplicates and pastes keep their own size.
   */
  newItemSize?: ItemSize;
  /** Read-only, computed by GET /api/config from the effective settings; never stored. */
  display?: {
    animatedFolderBackgrounds?: boolean;
    /** The global "Animations" setting: the editor's drop and merge animations. */
    animations?: 'on' | 'off' | 'always';
    /** The global "Keep the tabs and Recently used at the top while scrolling" (lib/layout/stickyBars). */
    stickyBars?: boolean;
  };
  tabs: LayoutTab[];
  /**
   * An index entry from GET /api/config?dashboard= (id, name, path, order, revision, display,
   * settings and header only; no tabs). Never rendered, searched or edited: the store fetches the whole
   * dashboard first. Absent on a whole dashboard.
   */
  partial?: true;
  [k: string]: unknown;
}

export interface LayoutDoc {
  schemaVersion: 3;
  /**
   * The stored layout format: geometry.LAYOUT_VERSION is the form this build writes.
   * Absent or any other value: another form (or another server); the editor refuses to save into it.
   */
  layoutVersion?: number;
  dashboards: LayoutDashboard[];
  /**
   * The global "Show the edit and Settings buttons when signed out" setting, computed per read and
   * never stored. Absent (an older server): on. Read it through signedOutButtonsHidden.
   */
  signedOutButtons?: boolean;
  /**
   * The global "Date and time style" setting, computed per read and never stored. Absent (an older
   * server): the default. lib/utils/dateTime.ts follows it.
   */
  dateStyle?: DateStyle;
  /**
   * The HOPS time zone (Settings › Global settings › Time zone; an IANA name such as "Europe/London"),
   * computed per read and never stored. Absent (an older server): UTC. lib/utils/dateTime.ts shows
   * every time in it (tenet 13).
   */
  timeZone?: string;
  /**
   * Only the owner's internal builds send it (true): the party themes (the edit-mode logo easter egg)
   * then come in order, one per party. Absent in every release build: a random theme.
   */
  partyCycle?: boolean;
  /**
   * Set when the server sent the signed-out view (no full sign-in): a signed-in-only script tile
   * without its computer, script and time limit, and status checks without their rules. Never
   * edited or saved from: the editor reloads the whole config first (ensureFullConfig).
   */
  signedOutView?: boolean;
  /**
   * Signed-out view only: there are dashboards, and every one is Admin only, so this view has none.
   * "/" then says so instead of "No dashboards yet".
   */
  allAdminOnly?: boolean;
}
