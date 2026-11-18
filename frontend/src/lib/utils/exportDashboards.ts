// THE export of dashboards to a file (Import reads it back), used by Settings › Dashboards (Export
// all, and Export on each row) and by the export dialog opened from edit mode, so the two can never
// say different things. It exports what the server holds (the SAVED version). Every outcome is said:
// a success, the pictures left out, a file too big to import back, or the failure with its reason.
import { exportConfig } from '$lib/utils/api';
import { ensureFullConfig } from '$lib/stores/config';
import { toast } from '$lib/stores/toast';
import { missingAssetsWarning } from '$lib/utils/exportResult';

/** Every dashboard, or one. */
export type ExportTarget = 'all' | { id: string; name: string };

/** The reason of a failure, in words (never just "failed"). */
function reasonOf(e: unknown): string {
  return e instanceof Error && e.message ? e.message.trim().replace(/\.+$/, '') : 'the request failed';
}

function download(blob: Blob, filename: string): void {
  const url = window.URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  window.URL.revokeObjectURL(url);
  document.body.removeChild(a);
}

/** The file name: hops-all-dashboards-<date>.json or hops-<name>-<date>.json. */
export function exportFileName(target: ExportTarget, now = new Date()): string {
  const day = now.toISOString().split('T')[0];
  if (target === 'all') return `hops-all-dashboards-${day}.json`;
  const safe = target.name.toLowerCase().replace(/\s+/g, '-').replace(/[^a-z0-9-]/g, '');
  return `hops-${safe || 'dashboard'}-${day}.json`;
}

/**
 * Export and download. Resolves to null when the file was made (warnings, if any, stay on screen
 * until dismissed), or to the failure in words ("Export failed: <reason>"), which is also toasted.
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
    const { blob, missing, importWarning } = await exportConfig('json', target === 'all' ? 'all-dashboards' : target.id);
    download(blob, exportFileName(target));
    const warning = missingAssetsWarning(missing);
    if (warning) toast.warning(warning, 0);
    if (importWarning) toast.warning(importWarning, 0);
    if (!warning && !importWarning) toast.success(target === 'all' ? 'All dashboards exported' : `Exported "${target.name}"`);
    return null;
  } catch (e) {
    const msg = `Couldn't export: ${reasonOf(e)}`;
    toast.error(msg);
    return msg;
  }
}
