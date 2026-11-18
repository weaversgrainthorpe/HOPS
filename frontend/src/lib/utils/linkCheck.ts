/**
 * Settings › Dashboards › Dead links › "Check all links now": the wording of a scan's summary
 * (always what was and wasn't checked, never a bare "all fine") and the edit behind "Turn on status checks"
 * (the ticked tiles' own status check turned On). Pure, so both are unit-tested.
 */
import type { LinkCheck, LinkCheckFailure, LinkCheckNotChecked } from './api';
import type { Container, LayoutDashboard, LayoutNode } from '$lib/types/layout';

/** "1 tile", "3 tiles". */
export const count = (n: number, one: string, many = `${one}s`): string => `${n} ${n === 1 ? one : many}`;

/** The not-checked counts in words, largest groups first in a fixed order; [] when none. */
export function notCheckedParts(nc: LinkCheckNotChecked): string[] {
  const parts: Array<[number, string]> = [
    [nc.sshScripts, count(nc.sshScripts, 'SSH script tile')],
    [nc.notes, count(nc.notes, 'note')],
    [nc.noAddress, count(nc.noAddress, 'tile with no address', 'tiles with no address')],
    [nc.notWeb, count(nc.notWeb, "tile whose address isn't a web or SSH address", "tiles whose address isn't a web or SSH address")],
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

/** A finished check's result: how many didn't answer, or that all answered. */
const answered = (c: LinkCheck) => {
  const f = c.failed.length;
  if (f > 0) return `${f} didn't answer`;
  return c.checked === 1 ? 'it answered' : c.checked === 2 ? 'both answered' : `all ${c.checked} answered`;
};

/**
 * A stopped check's result so far. Never an all-clear: with nothing checked it says so, and a
 * partial "all answered" always names how many were actually checked.
 */
const answeredSoFar = (c: LinkCheck) => {
  if (c.checked === 0) return 'nothing was checked before it stopped';
  const f = c.failed.length;
  if (f > 0) return `${f} didn't answer so far`;
  return c.checked === 1 ? 'the 1 checked answered' : `all ${c.checked} checked answered`;
};

/** " (4 of them SSH, tested by connecting to their port)" or ''. */
const sshNote = (c: LinkCheck) =>
  c.sshTotal > 0 ? ` (${c.sshTotal === c.total ? (c.total === 1 ? 'an SSH tile' : 'all SSH tiles') : `${c.sshTotal} of them SSH`}, tested by connecting to ${c.sshTotal === 1 ? 'its' : 'their'} port)` : '';

/** Link tiles that have an address but weren't tested (not notes or SSH script tiles). */
const untestedLinks = (c: LinkCheck) => c.notChecked.noAddress + c.notChecked.notWeb + c.notChecked.blocked > 0;

/** The headline: progress while running, then what happened. Never a bare "all fine". */
export function summaryText(c: LinkCheck): string {
  if (c.total === 0) {
    return untestedLinks(c)
      ? 'Nothing was checked: no link tile has an address HOPS can test (see below).'
      : 'Nothing was checked: there are no link tiles with an address to check.';
  }
  switch (c.state) {
    case 'running':
      return `Checked ${c.checked} of ${count(c.total, 'tile')}…${c.failed.length ? ` ${c.failed.length} didn't answer so far.` : ''}`;
    case 'done':
      return `Checked ${count(c.checked, 'tile')}${sshNote(c)}: ${answered(c)}.`;
    case 'cancelled':
      return `Cancelled after checking ${c.checked} of ${count(c.total, 'tile')}: ${answeredSoFar(c)}.`;
    case 'abandoned':
    case 'stopped':
      return `Stopped after checking ${c.checked} of ${count(c.total, 'tile')}${c.stopReason ? ` (${c.stopReason})` : ''}: ${answeredSoFar(c)}.`;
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

// ---- the results list: reason groups, filters, sort, and when the check ran

export type ReasonGroup = 'timeout' | 'connect' | 'http4' | 'http5' | 'other';
export const REASON_GROUPS: ReadonlyArray<[ReasonGroup, string]> = [
  ['timeout', 'Timed out'],
  ['connect', "Couldn't connect"],
  ['http4', 'Answered with an error (404, 403…)'],
  ['http5', 'Service problem (500, 502…)'],
  ['other', 'Other']
];

/** The group a failure's reason falls in (the row keeps its exact reason text). */
export function reasonGroup(f: Pick<LinkCheckFailure, 'reason' | 'detail' | 'kind'>): ReasonGroup {
  // HOPS names the group (by answer code, or the failure's cause); the text match is for a check
  // kept from before it did.
  if (f.kind && REASON_GROUPS.some(([g]) => g === f.kind)) return f.kind;
  const r = (f.reason || '').trim().toLowerCase();
  const all = `${r} ${(f.detail || '').toLowerCase()}`;
  if (/^http 4\d\d\b/.test(r)) return 'http4';
  if (/^http 5\d\d\b/.test(r)) return 'http5';
  if (r.startsWith('timed out') || /\btimeout\b|deadline exceeded/.test(all)) return 'timeout';
  if (/connection refused|connection reset|host unreachable|network unreachable|no route to host|name not found|name lookup failed|no such host/.test(all)) {
    return 'connect';
  }
  return 'other';
}

/** A row can be ticked for Turn on status checks: not watched, nothing above it Disabled, still exists. */
export const watchable = (f: LinkCheckFailure): boolean => !f.watched && !f.stoppedBy && !f.gone;

export type ResultSort = 'where' | 'name' | 'address' | 'reason';
export const RESULT_SORTS: ReadonlyArray<[ResultSort, string]> = [
  ['where', 'Where it is'],
  ['name', 'Name'],
  ['address', 'Address'],
  ['reason', 'Reason']
];

/** The results list's filters and sort (remembered per browser). '' means any. */
export interface ResultView {
  dashboard: string;
  tab: string;
  folder: string;
  reason: '' | ReasonGroup;
  watchableOnly: boolean;
  text: string;
  sort: ResultSort;
}
export const DEFAULT_VIEW: ResultView = { dashboard: '', tab: '', folder: '', reason: '', watchableOnly: false, text: '', sort: 'where' };

/** True when any filter narrows the list (the sort doesn't). */
export const filtering = (v: ResultView): boolean =>
  !!(v.dashboard || v.tab || v.folder || v.reason || v.watchableOnly || v.text.trim());

/** A remembered view read back safely: anything unreadable falls back to the default. */
export function viewFrom(raw: unknown): ResultView {
  const o = raw && typeof raw === 'object' ? (raw as Record<string, unknown>) : {};
  const s = (k: string) => (typeof o[k] === 'string' ? (o[k] as string) : '');
  const reason = REASON_GROUPS.some(([g]) => g === o.reason) ? (o.reason as ReasonGroup) : '';
  const sort = RESULT_SORTS.some(([k]) => k === o.sort) ? (o.sort as ResultSort) : 'where';
  return { dashboard: s('dashboard'), tab: s('tab'), folder: s('folder'), reason, watchableOnly: o.watchableOnly === true, text: s('text'), sort };
}

export interface Option {
  value: string;
  label: string;
  count: number;
}

const named = (s: string | undefined) => s || '(no name)';

/** The dashboards the rows are on, in reading order. */
export function dashboardOptions(rows: readonly LinkCheckFailure[]): Option[] {
  const m = new Map<string, Option>();
  for (const f of byWhere(rows)) {
    const o = m.get(f.dashboardId) ?? { value: f.dashboardId, label: named(f.dashboardName || f.path[0]), count: 0 };
    o.count++;
    m.set(f.dashboardId, o);
  }
  return [...m.values()];
}

/** The tabs of `dashboard` the rows are on. */
export function tabOptions(rows: readonly LinkCheckFailure[], dashboard: string): Option[] {
  const m = new Map<string, Option>();
  for (const f of byWhere(rows)) {
    if (f.dashboardId !== dashboard) continue;
    const o = m.get(f.tabId) ?? { value: f.tabId, label: named(f.path[1]), count: 0 };
    o.count++;
    m.set(f.tabId, o);
  }
  return [...m.values()];
}

/** The folders (any depth, labelled with their path) of `tab` the rows are in; a folder counts its sub-folders' rows. */
export function folderOptions(rows: readonly LinkCheckFailure[], dashboard: string, tab: string): Option[] {
  const m = new Map<string, Option>();
  for (const f of byWhere(rows)) {
    if (f.dashboardId !== dashboard || f.tabId !== tab) continue;
    f.folderIds.forEach((id, i) => {
      const o = m.get(id) ?? { value: id, label: f.path.slice(2, 3 + i).map(named).join(' › '), count: 0 };
      o.count++;
      m.set(id, o);
    });
  }
  return [...m.values()];
}

/** The reason groups present, with counts. */
export function reasonOptions(rows: readonly LinkCheckFailure[]): Option[] {
  return REASON_GROUPS.map(([value, label]) => ({ value, label, count: rows.filter((f) => reasonGroup(f) === value).length })).filter(
    (o) => o.count > 0
  );
}

/**
 * The view with any dashboard, tab or folder no row is in any more dropped (a remembered filter for
 * a place that has gone would otherwise hide every row with nothing on screen to say why).
 */
export function validView(v: ResultView, rows: readonly LinkCheckFailure[]): ResultView {
  const out = { ...v };
  if (out.dashboard && !rows.some((f) => f.dashboardId === out.dashboard)) out.dashboard = '';
  if (!out.dashboard) out.tab = '';
  if (out.tab && !rows.some((f) => f.dashboardId === out.dashboard && f.tabId === out.tab)) out.tab = '';
  if (!out.tab) out.folder = '';
  if (out.folder && !rows.some((f) => f.tabId === out.tab && f.folderIds.includes(out.folder))) out.folder = '';
  return out;
}

/** The rows the filters let through. */
export function filterRows(rows: readonly LinkCheckFailure[], v: ResultView): LinkCheckFailure[] {
  const q = v.text.trim().toLowerCase();
  return rows.filter(
    (f) =>
      (!v.dashboard || f.dashboardId === v.dashboard) &&
      (!v.tab || f.tabId === v.tab) &&
      (!v.folder || f.folderIds.includes(v.folder)) &&
      (!v.reason || reasonGroup(f) === v.reason) &&
      (!v.watchableOnly || watchable(f)) &&
      (!q || [f.name, f.url, f.nowUrl ?? ''].some((s) => (s || '').toLowerCase().includes(q)))
  );
}

const orderOf = (f: LinkCheckFailure, i: number) => (typeof f.order === 'number' ? f.order : i);
function byWhere(rows: readonly LinkCheckFailure[]): LinkCheckFailure[] {
  return rows.map((f, i) => ({ f, k: orderOf(f, i) })).sort((a, b) => a.k - b.k).map((x) => x.f);
}

/** The rows sorted; ties keep reading order. */
export function sortRows(rows: readonly LinkCheckFailure[], sort: ResultSort): LinkCheckFailure[] {
  const where = byWhere(rows);
  if (sort === 'where') return where;
  const cmp = (a: string, b: string) => a.localeCompare(b, undefined, { sensitivity: 'base', numeric: true });
  const groupAt = (f: LinkCheckFailure) => REASON_GROUPS.findIndex(([g]) => g === reasonGroup(f));
  const key: Record<Exclude<ResultSort, 'where'>, (a: LinkCheckFailure, b: LinkCheckFailure) => number> = {
    name: (a, b) => cmp(a.name || '', b.name || ''),
    address: (a, b) => cmp(a.url || '', b.url || ''),
    reason: (a, b) => groupAt(a) - groupAt(b) || cmp(a.reason || '', b.reason || '')
  };
  return [...where].sort(key[sort]); // Array.prototype.sort is stable: ties stay in reading order
}

/** "Showing 40 of 743" / "Showing all 743". */
export function showingText(shown: number, total: number): string {
  return shown === total ? `Showing all ${total}` : `Showing ${shown} of ${total}`;
}

/** "3 ticked rows are hidden by the filters" or ''. */
export function hiddenTickedText(n: number): string {
  if (n <= 0) return '';
  return `${count(n, 'ticked row')} ${n === 1 ? 'is' : 'are'} hidden by the filters; Turn on status checks includes ${n === 1 ? 'it' : 'them'}.`;
}

const pad = (n: number) => String(n).padStart(2, '0');
const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec'];

/** "just now", "1 minute ago", "12 minutes ago", "3 hours ago", "2 days ago". */
export function agoText(ms: number): string {
  const min = Math.floor(Math.max(0, ms) / 60000);
  if (min < 1) return 'just now';
  if (min < 60) return `${count(min, 'minute')} ago`;
  const h = Math.floor(min / 60);
  if (h < 24) return `${count(h, 'hour')} ago`;
  return `${count(Math.floor(h / 24), 'day')} ago`;
}

/**
 * Where the shown results come from: "Results of the check at 10:42 today (12 minutes ago)." A check
 * that stopped early says its results are partial. '' while it runs or when the time is unreadable.
 */
export function provenanceText(c: LinkCheck, now: Date = new Date()): string {
  if (c.state === 'running') return '';
  const at = new Date(c.finishedAt || c.startedAt);
  if (Number.isNaN(at.getTime())) return '';
  const day = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  const days = Math.round((day(now) - day(at)) / 86400000);
  const clock = `${pad(at.getHours())}:${pad(at.getMinutes())}`;
  const when =
    days === 0 ? `at ${clock} today` : days === 1 ? `at ${clock} yesterday` : `on ${at.getDate()} ${MONTHS[at.getMonth()]} at ${clock}`;
  const partial =
    c.state === 'done'
      ? ''
      : ` It ${c.state === 'cancelled' ? 'was cancelled' : 'stopped'} before it finished, so these results are partial.`;
  return `Results of the check ${when} (${agoText(now.getTime() - at.getTime())}).${partial}`;
}
