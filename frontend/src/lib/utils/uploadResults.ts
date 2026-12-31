/**
 * What a batch of uploads came to (Settings › Icons, Settings › Backgrounds): one line per file and
 * one summary, the same words on both pages (shared/UploadResults.svelte shows them).
 */
import { endSentence } from '#lib/utils/errors.ts';
import { countWords, formatCount } from '#lib/utils/formatCount.ts';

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

/** The summary line for a batch of uploads: "Uploaded 2 icons.", "Uploaded 1 background; couldn't upload 1.", "Couldn't
 *  upload "router.png"." (R7: what failed, by name; each file's line below says why). Task 5.A8c, S3. */
export function uploadSummary(results: readonly UploadOutcome[], noun: UploadNoun): string {
	const ok = results.filter((r) => r.ok).length;
	const failed = results.length - ok;
	const n = (k: number) => countWords(k, noun.one, noun.many);
	if (failed === 0) return `Uploaded ${n(ok)}.`;
	if (ok === 0) return results.length === 1 ? `Couldn't upload "${results[0].file}".` : `Couldn't upload any of the ${formatCount(results.length)} files.`;
	return `Uploaded ${n(ok)}; couldn't upload ${formatCount(failed)}.`;
}

/** The results in one piece of text, for when their card has nowhere to be: the summary, then each failed file by name
 *  and why (files that failed for the same reason share it). */
export function uploadResultsText(results: readonly UploadOutcome[], noun: UploadNoun): string {
	const summary = uploadSummary(results, noun);
	if (results.length === 1 && !results[0].ok) return `${summary.slice(0, -1)}: ${endSentence(results[0].message)}`;
	const why = new Map<string, string[]>();
	for (const r of results) if (!r.ok) why.set(r.message, [...(why.get(r.message) ?? []), `"${r.file}"`]);
	return [summary, ...[...why].map(([reason, files]) => `${files.join(', ')}: not uploaded: ${endSentence(reason)}`)].join(' ');
}

/** The upload's progress line, the same in every upload place: "Uploading 2 of 5…", or "Uploading…" for one. */
export function uploadingText(index: number, count: number): string {
  return count > 1 ? `Uploading ${formatCount(index + 1)} of ${formatCount(count)}…` : 'Uploading…';
}
