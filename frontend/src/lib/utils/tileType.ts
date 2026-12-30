import { formatDuration } from './dateTime';
import type { TileItem } from '#lib/types/index.ts';

/** The tile fields only a remote script tile carries: its script part (the server refuses it on any other kind). */
export const SSH_ONLY_FIELDS = ['script'] as const;

/** The tile fields only a link tile carries: its link part (address, away address, how it opens, its status check). */
export const LINK_ONLY_FIELDS = ['link'] as const;

/** The tile fields only a note carries: its note part (shape, pin, tape and where they sit). */
export const NOTE_ONLY_FIELDS = ['note'] as const;

/**
 * The entry as it must be stored once it is of `kind`: the other kinds' own fields removed (pure; the
 * input is untouched). To link it drops the script and note parts; to note, the script and link parts; to
 * script, the link and note parts. The editor calls this on save so that switching a tile's kind never produces a
 * save the server refuses. Nothing else is touched, and `kind` is set.
 */
export function fieldsForType<T extends Partial<TileItem>>(entry: T, kind: TileItem['kind']): T {
  const out: Record<string, unknown> = { ...entry };
  const drop: readonly string[] =
    kind === 'script' ? [...LINK_ONLY_FIELDS, ...NOTE_ONLY_FIELDS]
    : kind === 'note' ? [...SSH_ONLY_FIELDS, ...LINK_ONLY_FIELDS]
    : [...SSH_ONLY_FIELDS, ...NOTE_ONLY_FIELDS];
  for (const k of drop) delete out[k];
  out.kind = kind;
  return out as T;
}

/** Limits of a remote script tile: the server's (verify.go), generated. */
import { SSH_ACTION_MAX_CHARS, SSH_COMPUTER_MAX_CHARS, SSH_STOP_AFTER_MINUTES_MAX } from '#lib/generated/limits.ts';
import { formatCount } from './formatCount';
export { SSH_ACTION_MAX_CHARS, SSH_COMPUTER_MAX_CHARS, SSH_STOP_AFTER_MINUTES_MAX };

/**
 * What's wrong with a remote script tile's fields, by the server's rules (verify.go checkSshScripts):
 * computer is a computer's id (1 to 64 characters); action is 1 to 200 characters (code points) with no
 * slash or backslash; stopAfterMinutes, when set, is a whole number from 1 to 10080. The editor checks these before
 * Save, so the server never has to refuse them. `typed`: the script's name is typed, not chosen from the computer's list.
 */
export function sshScriptProblems(f: { computer: string; action: string; stopAfterMinutes?: number; typed?: boolean }): {
  computer?: string;
  action?: string;
  stopAfter?: string;
} {
  const out: { computer?: string; action?: string; stopAfter?: string } = {};
  const cc = [...f.computer].length;
  if (f.computer.trim() === '' || cc > SSH_COMPUTER_MAX_CHARS) out.computer = 'Choose the computer this script runs on.';
  const chars = [...f.action].length;
  if (f.action.trim() === '') out.action = f.typed ? 'Type the name of the script to run.' : 'Choose the script to run.';
  else if (chars > SSH_ACTION_MAX_CHARS) out.action = `The script name is ${formatCount(chars)} characters: it must be 1 to ${SSH_ACTION_MAX_CHARS}.`;
  else if (/[/\\]/.test(f.action)) out.action = "A script name can't contain a slash or backslash: it's a name in the HOPS actions folder, not a path.";
  const m = f.stopAfterMinutes;
  if (m !== undefined && !(Number.isInteger(m) && m >= 1 && m <= SSH_STOP_AFTER_MINUTES_MAX)) {
    out.stopAfter = `The time limit must be a whole number from 1 to ${formatCount(SSH_STOP_AFTER_MINUTES_MAX)} minutes (${formatDuration(SSH_STOP_AFTER_MINUTES_MAX * 60_000)}).`;
  }
  return out;
}

/**
 * Whether a remote script tile runs only for people signed in to HOPS. Safe by default: a tile without the
 * field (a new tile, one being changed to Remote script, an import or a hand-written file) is signed-in only;
 * visitors may run it only when the field is explicitly false (stored as Anyone). The server reads it the
 * same way (scriptSignedInOnly). Duplicates and copies keep the tile's own value.
 */
export function startsSignedInOnly(entry: Partial<TileItem>): boolean {
  return entry.script?.signedInOnly !== false;
}
