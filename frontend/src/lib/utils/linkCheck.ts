/**
 * Settings › Dashboards › Dead links › "Check all links now": the wording of a scan's summary
 * (always what was and wasn't checked, never a bare "all fine") and the edit behind "Watch these"
 * (the ticked tiles' own status check turned On). Pure, so both are unit-tested.
 */
import type { LinkCheck, LinkCheckNotChecked } from './api';
import type { Container, LayoutDashboard, LayoutNode } from '$lib/types/layout';

/** "1 tile", "3 tiles". */
export const count = (n: number, one: string, many = `${one}s`): string => `${n} ${n === 1 ? one : many}`;

/** The not-checked counts in words, largest groups first in a fixed order; [] when none. */
export function notCheckedParts(nc: LinkCheckNotChecked): string[] {
  const parts: Array<[number, string]> = [
    [nc.sshScripts, count(nc.sshScripts, 'SSH script tile')],
    [nc.notes, count(nc.notes, 'note')],
    [nc.noAddress, count(nc.noAddress, 'tile with no address', 'tiles with no address')],
    [nc.notWeb, count(nc.notWeb, "tile whose address isn't http(s) or ssh", "tiles whose address isn't http(s) or ssh")],
    [nc.blocked, `${nc.blocked} blocked`]
  ];
  return parts.filter(([n]) => n > 0).map(([, s]) => s);
}

/** "Not checked: 3 SSH script tiles, 2 notes, 1 blocked." or '' when everything was a link tile. */
export function notCheckedText(c: LinkCheck): string {
  const parts = notCheckedParts(c.notChecked);
  const reached = c.state === 'running' || c.state === 'done' ? 0 : c.total - c.checked;
  if (reached > 0) parts.unshift(`${count(reached, 'link tile')} not reached before it stopped`);
  return parts.length ? `Not checked: ${parts.join(', ')}.` : '';
}

const answered = (c: LinkCheck) => {
  const f = c.failed.length;
  return f === 0 ? 'every one answered' : `${f} didn't answer`;
};

/** " (4 of them SSH tiles, by connecting to their port)" or ''. */
const sshNote = (c: LinkCheck) =>
  c.sshTotal > 0 ? ` (${c.sshTotal === c.total ? (c.total === 1 ? 'an SSH tile' : 'all SSH tiles') : `${c.sshTotal} of them SSH`}, tested by connecting to ${c.sshTotal === 1 ? 'its' : 'their'} port)` : '';

/** The headline: progress while running, then what happened. Never a bare "all fine". */
export function summaryText(c: LinkCheck): string {
  if (c.total === 0) return 'Nothing was checked: there are no link tiles with an address to check.';
  switch (c.state) {
    case 'running':
      return `Checked ${c.checked} of ${count(c.total, 'tile')}…${c.failed.length ? ` ${c.failed.length} didn't answer so far.` : ''}`;
    case 'done':
      return `Checked ${count(c.checked, 'tile')}${sshNote(c)}: ${answered(c)}.`;
    case 'cancelled':
      return `Cancelled after checking ${c.checked} of ${count(c.total, 'tile')}: ${answered(c)} so far.`;
    case 'abandoned':
    case 'stopped':
      return `Stopped after checking ${c.checked} of ${count(c.total, 'tile')}${c.stopReason ? ` (${c.stopReason})` : ''}: ${answered(c)} so far.`;
  }
  return `Checked ${c.checked} of ${count(c.total, 'tile')}.`;
}

/**
 * `d` with the status check of every tile in `ids` turned On, keeping each tile's own rules (the
 * tile dialog's edit: an absent statusCheck gets the dialog's default interval). Also returns the
 * ids it found, so a tile deleted since the scan is reported, never silently skipped.
 */
export function watchTiles(d: LayoutDashboard, ids: ReadonlySet<string>): { dashboard: LayoutDashboard; found: Set<string> } {
  const found = new Set<string>();
  const turnOn = (c: Container): Container => ({
    ...c,
    children: (c.children ?? []).map((n): LayoutNode => {
      if (n.kind === 'folder') return { ...n, content: turnOn(n.content) };
      if (n.kind !== 'tile' || !ids.has(n.id)) return n;
      found.add(n.id);
      const prev = n.statusCheck && typeof n.statusCheck === 'object' && !Array.isArray(n.statusCheck) ? n.statusCheck : undefined;
      return { ...n, statusCheck: { ...(prev ?? { interval: 60 }), type: 'http', enabled: true } } as LayoutNode;
    })
  });
  return { dashboard: { ...d, tabs: d.tabs.map((t) => ({ ...t, root: turnOn(t.root) })) }, found };
}
