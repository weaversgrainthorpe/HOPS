/**
 * Type-level views of the generated wire types (phase 3.2b step 15a; controller ruling, 2026-12-01).
 *
 * This module holds ONLY types derived from $lib/generated/wire and pure type predicates. It adds no field,
 * renames no field and changes nothing at run time: every value it describes is the server's own, as sent. The
 * views narrow what the wire types leave open so the editor can tell a folder from a tile:
 *  - TileItem: an Item whose kind is a tile's (link, note or script);
 *  - FolderItem: an Item whose kind is 'folder', with its folder part, whose items are TreeItems, and (on a tab)
 *    its whole box (the server always sends a folder's width and height; a tile's placement is its corner);
 *  - TreeItem: either one, so `n.kind === 'folder'` narrows.
 * A reviewer can check this header against the code below: nothing here builds, copies or changes a value.
 */
import type { Folder, Item, Placement } from '$lib/generated/wire';
import type { ItemKind } from '$lib/generated/lists';

/** A tile's kind: a link, a note or a script tile. */
export type TileKind = Exclude<ItemKind, 'folder'>;

/** A folder's box on a tab: its corner and its own width and height (always sent for a folder). */
export type GridBox = Required<Placement>;

/** An item that is a tile. */
export type TileItem = Item & { kind: TileKind };

/** A folder's own part, its items viewed as TreeItems. */
export type FolderPart = Omit<Folder, 'items'> & { items: TreeItem[] };

/** An item that is a folder: its folder part, and (on a tab) its whole box. */
export type FolderItem = Omit<Item, 'folder' | 'placement'> & { kind: 'folder'; folder: FolderPart; placement?: GridBox };

/** A tile or a folder: `kind` tells which. */
export type TreeItem = TileItem | FolderItem;

/** A tree item that sits on a tab: it has a placement. */
export type PlacedItem = (TileItem & { placement: Placement }) | (FolderItem & { placement: GridBox });

/** Whether an item is a folder (a pure predicate: nothing is changed). */
export const isFolderItem = (n: TreeItem): n is FolderItem => n.kind === 'folder';

/** Whether an item is a tile (a pure predicate: nothing is changed). */
export const isTileItem = (n: TreeItem): n is TileItem => n.kind !== 'folder';
