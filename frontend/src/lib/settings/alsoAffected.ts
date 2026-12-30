/**
 * "Also affected": one short line in the Restart HOPS, Restore and Factory reset questions, saying who
 * else it reaches, from what HOPS already keeps (GET /api/also-affected: the other sign-ins with when
 * each was last used, the dashboards being edited, and the scripts running now, which go on on their
 * computers while HOPS loses sight of them). Viewers are never tracked: the line always
 * ends with what anyone viewing a dashboard sees. Never silent: when the server can't say, the line
 * says so (the admin can still go ahead).
 *
 * Relative times use agoText, the one "N minutes ago" helper (lib/utils/dateTime.ts).
 */
import { getAlsoAffected, type AlsoAffected } from '#lib/utils/api.ts';
import { confirm, confirmModalState, type ConfirmOptions } from '#lib/stores/confirmModal.ts';
import { agoText, hopsNow } from '#lib/utils/dateTime.ts';
import { countWords } from '#lib/utils/formatCount.ts';

export const VIEWERS_TEXT = 'Anyone viewing a dashboard will see it reload.';
export const UNKNOWN_TEXT = "HOPS couldn't tell who else is signed in, or whether a script is running.";
/** Shown in the question while the server is asked (never blocks the question or its buttons). */
export const CHECKING_TEXT = 'Checking who else is affected…';
/** How long the server may take before the line says it couldn't tell. */
export const ALSO_AFFECTED_TIMEOUT_MS = 5_000;

/** A dashboard as the line names it: "Home", or what is said when HOPS couldn't read its name. */
const named = (name: string) => (name ? `"${name}"` : "a dashboard (HOPS couldn't read its name)");
const quoted = (names: string[]) =>
  names.length <= 1 ? (names[0] ?? '') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;

/**
 * The scripts running now: they go on on their computers, and HOPS won't show how they end. A restore (`restoring`)
 * can bring back a HOPS from before a script's computer was added; that computer's helper then ends, and its scripts
 * with it.
 */
function scriptsText(scripts: AlsoAffected['runningScripts'], restoring: boolean): string {
  if (scripts.length === 0) return '';
  const one = scripts.length === 1;
  const names = quoted(scripts.map((s) => `"${s.action}" on "${s.computerName}"`));
  const added = !restoring
    ? ''
    : one
      ? ` If the backup is from before "${scripts[0].computerName}" was added to HOPS, the script stops.`
      : ' If the backup is from before one of those computers was added to HOPS, its scripts stop.';
  return (
    (one ? `the script ${names} is running: it goes on running there, and HOPS won't show how it ends.` : `the scripts ${names} are running: they go on running there, and HOPS won't show how they end.`) +
    added
  );
}

/** The line, in words, for what the server said (null: it couldn't say). `now` in ms; `restoring`: before a restore. */
export function alsoAffectedText(a: AlsoAffected | null, now: number = hopsNow(), restoring = false): string {
  if (!a) return `Also affected: ${UNKNOWN_TEXT} ${VIEWERS_TEXT}`;
  const others = a.otherSignIns ?? [];
  const n = others.length;
  const clauses: string[] = [];
  if (n > 0) {
    const ms = now - Date.parse(others[0].lastActive);
    const when = Number.isFinite(ms) ? ` (${n === 1 ? 'active' : 'one active'} ${agoText(ms)})` : '';
    clauses.push(`the admin is signed in on ${countWords(n, 'other browser')}${when}`);
  }
  const elsewhere = (a.editing ?? []).filter((e) => !e.here).map((e) => named(e.dashboardName));
  const here = (a.editing ?? []).filter((e) => e.here).map((e) => named(e.dashboardName));
  const be = (names: string[]) => (names.length === 1 ? 'is' : 'are');
  if (elsewhere.length > 0) {
    const where = n === 0 ? 'another browser' : n === 1 ? 'that browser' : 'one of them';
    clauses.push(`${quoted(elsewhere)} ${be(elsewhere)} being edited in ${where}`);
  }
  if (here.length > 0) clauses.push(`${quoted(here)} ${be(here)} being edited in this browser`);
  const scripts = scriptsText(a.runningScripts ?? [], restoring);
  if (clauses.length === 0) return scripts ? `Also affected: ${scripts} ${VIEWERS_TEXT}` : `Also affected: anyone viewing a dashboard will see it reload.`;
  const edited = elsewhere.length + here.length;
  const lost = edited === 0 ? '' : `; ${edited === 1 ? 'its' : 'their'} unsaved changes will be lost`;
  const alsoScripts = scripts ? ` ${scripts.charAt(0).toUpperCase()}${scripts.slice(1)}` : '';
  return `Also affected: ${clauses.join(', and ')}${lost}.${alsoScripts} ${VIEWERS_TEXT}`;
}

/** Ask the server, then the line (never throws, never waits past `timeoutMs`: a failure is said in the line). */
export async function readAlsoAffected(load?: () => Promise<AlsoAffected>, timeoutMs = ALSO_AFFECTED_TIMEOUT_MS, restoring = false): Promise<string> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const late = new Promise<null>((resolve) => {
    timer = setTimeout(() => resolve(null), timeoutMs);
  });
  let a: AlsoAffected | null = null;
  try {
    a = await Promise.race([(load ?? getAlsoAffected)(), late]);
  } catch {
    a = null;
  } finally {
    clearTimeout(timer);
  }
  return alsoAffectedText(a, undefined, restoring);
}

/**
 * The question (Restart HOPS, Restore, Factory reset) with its "Also affected" line: it opens at once,
 * the line says CHECKING_TEXT while the server is asked, then the line itself (or that HOPS couldn't
 * tell). The buttons work throughout. `restoring`: a yes applies a restore. True when confirmed.
 */
export function confirmWithAlsoAffected(
  options: ConfirmOptions,
  opts: { load?: () => Promise<AlsoAffected>; timeoutMs?: number; restoring?: boolean } = {}
): Promise<boolean> {
  // This question's own notes array: the line is filled in only while this question is still open.
  const notes = [...(options.notes ?? []), CHECKING_TEXT];
  const answer = confirm({ ...options, notes });
  void readAlsoAffected(opts.load, opts.timeoutMs, opts.restoring).then((line) => {
    confirmModalState.update((s) =>
      s.isOpen && s.options?.notes === notes
        ? { ...s, options: { ...s.options, notes: notes.map((n) => (n === CHECKING_TEXT ? line : n)) } }
        : s
    );
  });
  return answer;
}
