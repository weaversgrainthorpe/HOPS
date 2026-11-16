/**
 * The words of a folder's edit-mode notes, one source for every place that says them: the tab folder's
 * bar (Folder.svelte lookNotes), an inner folder's note icons (innerBarNotes) and the failed-background
 * badge (BackgroundFailedBadge).
 */
export const NOTE_TEXT = {
  unknownShape: (_shape: string) => "This folder's look isn't one this HOPS knows, so it shows as Rounded",
  unknownShapeFix: 'Pick a look in its dialog',
  unreadableColour: "Colour can't be read — theme colour shown",
  backgroundFailed: "Background image couldn't be loaded"
} as const;
