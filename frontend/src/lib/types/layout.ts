import type { Background, Entry } from './index';

/**
 * The five square item sizes, smallest first (geometry.ITEM_SIZES): Small 2 x 2 cells, Small+ 3 x 3,
 * Medium 4 x 4, Medium+ 6 x 6, Large 8 x 8 (geometry.sizeSpan).
 */
export type ItemSize = 'small' | 'smallplus' | 'medium' | 'mediumplus' | 'large';

export interface Placement {
  x: number;
  y: number;
  w: number;
  h: number;
  z?: number;
}

/**
 * A container: a tab's root (48 columns, placed children) or a folder's content (an ORDERED list,
 * no placements, no columns).
 */
export interface Container {
  columns?: number;
  children: LayoutNode[];
}

export interface TileNode extends Entry {
  kind: 'tile';
  /** On a tab only (its Size's span); a tile inside a folder has none. */
  placement?: Placement;
}

/**
 * A folder's look: Rounded, Simple tab, or one of the five real-folder looks. Only ever one
 * of these names (geometry.FOLDER_SHAPES; the server refuses anything else), never markup.
 */
export type FolderShape =
  | 'rounded' | 'simple-tab' | 'folder-flat' | 'folder-paper' | 'folder-outline' | 'folder-cartoon' | 'folder-open';
/** Where a tab shape's tab sits. Missing = left. */
export type TabPosition = 'left' | 'centre' | 'right';

export interface FolderNode {
  kind: 'folder';
  id: string;
  name: string;
  /** Optional text about the folder (the server checks it is text, as a tile's). Missing = none. */
  description?: string;
  icon?: string;
  iconUrl?: string;
  iconBgColor?: string;
  color?: string;
  opacity?: number;
  /** Auto (the one rule: the more readable of white and black), Light or Dark. Missing = Auto. */
  textColor?: 'auto' | 'light' | 'dark';
  display: 'expanded' | 'collapsed';
  /** Its size when minimised on a tab; kept but unused while inside a folder. */
  size?: ItemSize;
  /** The size every item inside it shows at. Missing = Medium. */
  contentSize?: ItemSize;
  /** Missing = Rounded (an unknown stored value also draws Rounded, with an edit-mode note). */
  shape?: FolderShape;
  /** Tab shapes only; missing = left. */
  tabPosition?: TabPosition;
  /** What the folder shows as its icon while minimised. Missing = 'contents'. */
  minimisedIcon?: 'contents' | 'own';
  showTitle?: boolean;
  /** Folder background; missing or inherit form = none of its own. */
  background?: Background;
  /** On a tab only (its open box); a folder inside a folder has none. */
  placement?: Placement;
  /**
   * Inside a folder only: the most items it opens to, in whole items (rows x cols); the server refuses
   * it on a tab-level folder (its placement is its open size). Missing = as many as fit.
   */
  openSize?: { rows: number; cols: number };
  content: Container;
  [k: string]: unknown;
}

export type LayoutNode = TileNode | FolderNode;

/** A node that sits on a tab: it has a placement (geometry.isPlaced is the runtime guard). */
export type PlacedNode = LayoutNode & { placement: Placement };

export interface LayoutTab {
  id: string;
  name: string;
  /** Tab background; missing or inherit form = the dashboard's shows. */
  background?: Background;
  root: Container;
  [k: string]: unknown;
}

export interface LayoutDashboard {
  id: string;
  name: string;
  path: string;
  revision: number;
  /** Display position among the dashboards (PUT /api/dashboards/order). */
  order?: number;
  /** Dashboard background; missing or inherit form = the global one. */
  background?: Background;
  /** Read-only, computed by GET /api/config from the effective settings; never stored. */
  display?: {
    animatedFolderBackgrounds?: boolean;
    /** The global "Animations" setting: the editor's drop and merge animations. */
    animations?: 'on' | 'off' | 'always';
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
}
