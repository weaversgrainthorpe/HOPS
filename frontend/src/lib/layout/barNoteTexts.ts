/**
 * The words of a folder's edit-mode notes, one source for every place that says them: the tab folder's
 * bar (Folder.svelte lookNotes), an inner folder's note icons (innerBarNotes), the failed-background
 * badge (BackgroundFailedBadge) and a folder's size notes and their fix (folderNotes).
 */
import { isOutsidePicture } from '$lib/utils/hopsPicture';

export const NOTE_TEXT = {
  unknownShape: (_shape: string) => "This folder's look isn't one this HOPS knows, so it shows as Rounded",
  unknownShapeFix: 'Pick a look in Edit folder › Look',
  unreadableColour: "Its colour can't be read, so the theme colour shows. Pick a colour in Edit folder.",
  backgroundFailed: "Background image couldn't be loaded",
  /** A background still at a web address (HOPS couldn't copy it): never loaded from there (Task 166). */
  backgroundNotCopied: 'Background is at a web address on another site, so it isn\'t shown',
  /**
   * The size notes (folderNotes.boxNotes), in plain words with no grid sizes (owner K2, 2026-11-17): they
   * name what is shown smaller or not shown, and say how to fix it. `names` is "Plex" or "Plex" and 2 more.
   */
  shownSmaller: (names: string, many: boolean) => `${names} can't be shown at ${many ? 'their' : 'its'} full size`,
  notShown: (names: string, many: boolean) => `${names} ${many ? "aren't" : "isn't"} shown`,
  /** View mode's fix: only edit mode can change a size. */
  fixInEditMode: 'make this folder bigger in edit mode',
  /** Edit mode on a screen narrower than the one its size is counted at. */
  narrowScreen: 'on this screen. Edit on a wider screen, or make this folder bigger',
  /** Edit mode, a folder stored below its minimum with everything still shown. */
  belowMin: "This folder isn't big enough for what's in it",
  /** The one-click fix: its words, tip and accessible name. It says only what the click does, never the note. */
  makeBigEnough: 'Make this folder big enough'
} as const;

/** The note for a level's failed background pictures: "at a web address on another site" when each is
 *  an outside address (never loaded from there; put in by hand, Task 195), else "couldn't be loaded". */
export function backgroundNote(failed: readonly string[], level?: BackgroundLevel, label = ''): string {
  const which = label ? ` ${label}` : '';
  if (!(failed.length > 0 && failed.every((u) => isOutsidePicture(u)))) return `${NOTE_TEXT.backgroundFailed}${which}`;
  return level ? `${NOTE_TEXT.backgroundNotCopied}${which}. ${CHOOSE_ANOTHER[level]}` : `${NOTE_TEXT.backgroundNotCopied}${which}`;
}

/** The level whose background it is. */
export type BackgroundLevel = 'dashboard' | 'tab' | 'folder';

/** Where to choose another background, by level: the exact clicks (R5; Task 195 review F7). */
const CHOOSE_ANOTHER: Record<BackgroundLevel, string> = {
  dashboard: 'To choose another, click Dashboard (the pencil) in the editing bar, then Background',
  tab: 'To choose another, right-click the tab, choose its Edit…, then click Background…',
  folder: 'To choose another, right-click the folder, choose its Edit…, then click Background…'
};
