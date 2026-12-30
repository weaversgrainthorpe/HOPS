// THE export of dashboards to a file (Import reads it back), used by Settings › Dashboards (Export
// all, and Export on each row) and by the export dialog opened from edit mode, so the two can never
// say different things. It exports what the server holds (the SAVED version). Every outcome is said:
// a success, the pictures left out, a file too big to import back, or the failure with its reason.
import { exportConfig } from '#lib/utils/api.ts';
import { ensureFullConfig } from '#lib/stores/config.ts';
import { toast } from '#lib/stores/toast.ts';
import { missingAssetsWarning } from '#lib/utils/exportResult.ts';
import { errorReasonInline, withLead } from '#lib/utils/errors.ts';
import { downloadBlob as download, downloadName } from '#lib/utils/download.ts';

/** Every dashboard, or one. */
export type ExportTarget = 'all' | { id: string; name: string };

/** The reason of a failure, in words (never just "failed"). */
function reasonOf(e: unknown): string {
  return errorReasonInline(e);
}

/** The file name: hops-all-dashboards-<date>.json or hops-<name>-<date>.json (the one download name rule). */
export function exportFileName(target: ExportTarget, now = new Date()): string {
  return downloadName(target === 'all' ? 'all dashboards' : target.name, 'json', { now, fallback: 'dashboard' });
}

/**
 * Export and download. Resolves to null when the file was made (warnings, if any, stay on screen
 * until dismissed), or to the failure in words ("Couldn't export: <reason>", or HOPS's own words when they
 * already say so), which is also toasted.
 * Like Settings, it works from the whole config: loaded first if only the index is held.
 */
export async function exportDashboards(target: ExportTarget): Promise<string | null> {
  try {
    await ensureFullConfig();
  } catch (e) {
    const msg = `Couldn't export: couldn't load all your dashboards: ${reasonOf(e)}`;
    toast.error(msg);
    return msg;
  }
  try {
    const { blob, missing, importWarning } = await exportConfig(target === 'all' ? 'all-dashboards' : target.id);
    download(blob, exportFileName(target));
    const warning = missingAssetsWarning(missing);
    if (warning) toast.warning(warning, 0);
    if (importWarning) toast.warning(importWarning, 0);
    if (!warning && !importWarning) toast.success(target === 'all' ? 'All dashboards exported' : `Exported "${target.name}"`);
    return null;
  } catch (e) {
    const msg = withLead("Couldn't export", reasonOf(e));
    toast.error(msg);
    return msg;
  }
}
