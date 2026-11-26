/**
 * "Also affected": one short line in the Restart HOPS, Restore and Factory reset questions, saying who
 * else it reaches, from what HOPS already keeps (GET /api/also-affected: the other sign-ins with when
 * each was last used, and the dashboards being edited). Viewers are never tracked: the line always
 * ends with what anyone viewing a dashboard sees. Never silent: when the server can't say, the line
 * says so (the admin can still go ahead).
 *
 * Relative times use agoText, the one "N minutes ago" helper (lib/utils/dateTime.ts).
 */
import { getAlsoAffected, type AlsoAffected } from '$lib/utils/api';
import { confirm, confirmModalState, type ConfirmOptions } from '$lib/stores/confirmModal';
import { agoText, hopsNow } from '$lib/utils/dateTime';
import { countWords } from '$lib/utils/formatCount';

export const VIEWERS_TEXT = 'Anyone viewing a dashboard will see it reload.';
export const UNKNOWN_TEXT = "HOPS couldn't tell who else is signed in.";
/** Shown in the question while the server is asked (never blocks the question or its buttons). */
export const CHECKING_TEXT = 'Checking who else is affected…';
/** How long the server may take before the line says it couldn't tell. */
export const ALSO_AFFECTED_TIMEOUT_MS = 5_000;

/** A dashboard as the line names it: "Home", or what is said when HOPS couldn't read its name. */
const named = (name: string) => (name ? `"${name}"` : "a dashboard (HOPS couldn't read its name)");
const quoted = (names: string[]) =>
  names.length <= 1 ? (names[0] ?? '') : `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}`;

/** The line, in words, for what the server said (null: it couldn't say). `now` in ms. */
export function alsoAffectedText(a: AlsoAffected | null, now: number = hopsNow()): string {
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
  if (clauses.length === 0) return `Also affected: anyone viewing a dashboard will see it reload.`;
  const edited = elsewhere.length + here.length;
  const lost = edited === 0 ? '' : `; ${edited === 1 ? 'its' : 'their'} unsaved changes will be lost`;
  return `Also affected: ${clauses.join(', and ')}${lost}. ${VIEWERS_TEXT}`;
}

/** Ask the server, then the line (never throws, never waits past `timeoutMs`: a failure is said in the line). */
export async function readAlsoAffected(load?: () => Promise<AlsoAffected>, timeoutMs = ALSO_AFFECTED_TIMEOUT_MS): Promise<string> {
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
  return alsoAffectedText(a);
}

/**
 * The question (Restart HOPS, Restore, Factory reset) with its "Also affected" line: it opens at once,
 * the line says CHECKING_TEXT while the server is asked, then the line itself (or that HOPS couldn't
 * tell). The buttons work throughout. True when confirmed.
 */
export function confirmWithAlsoAffected(
  options: ConfirmOptions,
  opts: { load?: () => Promise<AlsoAffected>; timeoutMs?: number } = {}
): Promise<boolean> {
  // This question's own notes array: the line is filled in only while this question is still open.
  const notes = [...(options.notes ?? []), CHECKING_TEXT];
  const answer = confirm({ ...options, notes });
  void readAlsoAffected(opts.load, opts.timeoutMs).then((line) => {
    confirmModalState.update((s) =>
      s.isOpen && s.options?.notes === notes
        ? { ...s, options: { ...s.options, notes: notes.map((n) => (n === CHECKING_TEXT ? line : n)) } }
        : s
    );
  });
  return answer;
}
