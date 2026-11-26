/**
 * What a batch of uploads came to (Settings › Icons, Settings › Backgrounds): one line per file and
 * one summary, the same words on both pages (shared/UploadResults.svelte shows them).
 */
import { countWords, formatCount } from '$lib/utils/formatCount';

export interface UploadOutcome {
	file: string;
	ok: boolean;
	message: string;
}

/** What was uploaded: { one: 'icon', many: 'icons' }. */
export interface UploadNoun {
	one: string;
	many: string;
}

/** The summary line for a batch of uploads: "Uploaded 2 icons.", "Uploaded 1 background; 1 failed." */
export function uploadSummary(results: readonly UploadOutcome[], noun: UploadNoun): string {
	const ok = results.filter((r) => r.ok).length;
	const failed = results.length - ok;
	const n = (k: number) => countWords(k, noun.one, noun.many);
	if (failed === 0) return `Uploaded ${n(ok)}.`;
	if (ok === 0) return results.length === 1 ? 'The upload failed.' : `All ${formatCount(results.length)} uploads failed.`;
	return `Uploaded ${n(ok)}; ${formatCount(failed)} failed.`;
}

/** The upload's progress line, the same in every upload place: "Uploading 2 of 5…", or "Uploading…" for one. */
export function uploadingText(index: number, count: number): string {
  return count > 1 ? `Uploading ${formatCount(index + 1)} of ${formatCount(count)}…` : 'Uploading…';
}
