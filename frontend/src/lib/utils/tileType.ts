import type { Entry } from '$lib/types';

/** The tile fields only an SSH script tile may carry (the server refuses them on any other type). */
export const SSH_ONLY_FIELDS = ['action', 'showOutput', 'whenClicked', 'stopAfterMinutes'] as const;

/** The tile fields an SSH script tile may not carry: it opens no address and is never status-checked. */
export const LINK_ONLY_FIELDS = ['url', 'awayUrl', 'openMode', 'statusCheck'] as const;

/**
 * The entry as it must be stored once it is of `type`: the other types' type-only fields removed (pure;
 * the input is untouched). To link or note it drops the four SSH script fields; to sshScript it drops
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
