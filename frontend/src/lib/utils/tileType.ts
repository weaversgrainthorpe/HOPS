import { formatDuration } from './dateTime';
import type { Entry } from '$lib/types';

/** The tile fields only an SSH script tile may carry (the server refuses them on any other type). */
export const SSH_ONLY_FIELDS = ['computer', 'action', 'showOutput', 'whenClicked', 'stopAfterMinutes', 'signedInOnly'] as const;

/** The tile fields an SSH script tile may not carry: it opens no address and is never status-checked. */
export const LINK_ONLY_FIELDS = ['url', 'awayUrl', 'openMode', 'statusCheck'] as const;

/**
 * The entry as it must be stored once it is of `type`: the other types' type-only fields removed (pure;
 * the input is untouched). To link or note it drops the six SSH script fields; to sshScript it drops
 * url, awayUrl, openMode and statusCheck. The editor calls this on save so that switching a tile's
 * type never produces a save the server refuses. Nothing else is touched, and `type` is set.
 */
export function fieldsForType<T extends Partial<Entry>>(entry: T, type: Entry['type']): T {
  const out: Record<string, unknown> = { ...entry };
  const drop: readonly string[] = type === 'sshScript' ? LINK_ONLY_FIELDS : SSH_ONLY_FIELDS;
  for (const k of drop) delete out[k];
  out.type = type;
  return out as T;
}

/** Limits of an SSH script tile: the server's (verify.go), generated. */
import { SSH_ACTION_MAX_CHARS, SSH_COMPUTER_MAX_CHARS, SSH_STOP_AFTER_MINUTES_MAX } from '$lib/generated/limits';
export { SSH_ACTION_MAX_CHARS, SSH_COMPUTER_MAX_CHARS, SSH_STOP_AFTER_MINUTES_MAX };

/**
 * What's wrong with an SSH script tile's fields, by the server's rules (verify.go checkSshScripts):
 * computer is a computer's id (1 to 64 characters); action is 1 to 200 characters (code points) with no
 * / or \; stopAfterMinutes, when set, is a whole number from 1 to 10080. The editor checks these before
 * Save, so the server never has to refuse them.
 */
export function sshScriptProblems(f: { computer: string; action: string; stopAfterMinutes?: number }): {
  computer?: string;
  action?: string;
  stopAfter?: string;
} {
  const out: { computer?: string; action?: string; stopAfter?: string } = {};
  const cc = [...f.computer].length;
  if (f.computer.trim() === '' || cc > SSH_COMPUTER_MAX_CHARS) out.computer = 'Choose the computer this script runs on.';
  const chars = [...f.action].length;
  if (f.action.trim() === '') out.action = `Choose the script to run: a script name of 1 to ${SSH_ACTION_MAX_CHARS} characters.`;
  else if (chars > SSH_ACTION_MAX_CHARS) out.action = `The script name is ${chars} characters: it must be 1 to ${SSH_ACTION_MAX_CHARS}.`;
  else if (/[/\\]/.test(f.action)) out.action = "A script name can't contain / or \\: it's a name in the HOPS actions folder, not a path.";
  const m = f.stopAfterMinutes;
  if (m !== undefined && !(Number.isInteger(m) && m >= 1 && m <= SSH_STOP_AFTER_MINUTES_MAX)) {
    out.stopAfter = `The time limit must be a whole number from 1 to ${SSH_STOP_AFTER_MINUTES_MAX} minutes (${formatDuration(SSH_STOP_AFTER_MINUTES_MAX * 60_000)}).`;
  }
  return out;
}

/**
 * Whether an SSH script tile runs only for people signed in to HOPS. Safe by default: a tile without the
 * field (a new tile, one being changed to SSH script, an import or a hand-written file) is signed-in only;
 * visitors may run it only when the field is explicitly false (stored as Anyone). The server reads it the
 * same way (scriptSignedInOnly). Duplicates and copies keep the tile's own value.
 */
export function startsSignedInOnly(entry: Partial<Entry>): boolean {
  return entry.signedInOnly !== false;
}
