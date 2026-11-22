/**
 * The edit dialogs' titles name what they edit (owner, checklist BR5, Task 124): the pattern the
 * dialogs already had, "Edit tile" / "New tile", with the thing's name after a colon:
 * "Edit dashboard: Sample", "Edit tab: Home", "Edit folder: My homelab", "Edit tile: Jellyfin",
 * "Edit note: About these tiles". A new thing has no name yet: "New tile". The name is the one the
 * dialog opened with (it doesn't change as you type). Modal shows `titleName` after the title and
 * cuts a long one with … (its full text in the title attribute); the dialog's accessible name is
 * the whole visible title. The same for a category ("Edit category: Servers"), an icon or a
 * background picture ("Edit icon: plex") and a detector ("Edit detector: Proxmox", "New detector").
 */
export type EditKind = 'dashboard' | 'tab' | 'folder' | 'tile' | 'note' | 'category' | 'icon' | 'background' | 'detector';

export interface EditTitle {
  title: string;
  /** The thing's name, shown after "title: "; absent when it has none. */
  titleName?: string;
}

export function editTitle(kind: EditKind, name: unknown, isNew = false): EditTitle {
  if (isNew) return { title: `New ${kind}` };
  const n = typeof name === 'string' ? name.trim() : '';
  return n ? { title: `Edit ${kind}`, titleName: n } : { title: `Edit ${kind}` };
}
