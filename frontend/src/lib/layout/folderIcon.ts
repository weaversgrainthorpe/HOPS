import type { FolderItem } from '#lib/types/layout.ts';

/**
 * A minimised folder set to "A folder icon" shows an icon (not its contents): its own icon when it has
 * one, else a plain folder icon (FOLDER_ICON).
 */
export function minimisedShowsOwnIcon(f: FolderItem): boolean {
  return f.folder.minimisedIcon === 'own';
}

/** The plain folder icon a closed folder shows when "A folder icon" is chosen and none is set (bundled offline). */
export const FOLDER_ICON = 'mdi:folder';

/** Said in the dialog where "A folder icon" is chosen but no icon is set. */
export const NO_OWN_ICON_NOTE = 'No icon set, so it shows a folder icon.';
