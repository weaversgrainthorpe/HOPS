import type { Background } from './index';
import type { TreeItem } from './views';
export type { ConfigDashboard, GridBox, FolderItem, FolderPart, IndexDashboard, PlacedItem, TileItem, TileKind, TreeDashboard, TreeItem, TreeTab } from './views';
import type { ConfigDashboard } from './views';
export { isFolderItem, isTileItem, isWholeDashboard } from './views';
/** A tile's or folder's placement, as the server sends it (a tile's is its corner). */
export type { Placement } from '$lib/generated/wire';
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


/** A folder inside a folder's maximum, in its own tiles (FolderPart.maxTiles). */
export type { MaxTiles } from '$lib/generated/wire';
import type { MaxTiles } from '$lib/generated/wire';
/** The maximum of a folder inside a folder that stores none (R4). */
export const DEFAULT_MAX_TILES: Readonly<MaxTiles> = { cols: 4, rows: 3 };
/** The most columns and rows a maxTiles may ask for (generated from configdoc.MaxTilesLimit). */
export { MAX_TILES_LIMIT } from '$lib/generated/layout';

export interface LayoutDoc {
  schemaVersion: 3;
  /**
   * The stored layout format: geometry.LAYOUT_VERSION is the form this build writes.
   * Absent or any other value: another form (or another server); the editor refuses to save into it.
   */
  layoutVersion?: number;
  dashboards: ConfigDashboard[];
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
