// The latest scan as the server sends it (GET /api/discovery/scan, the wire's ScanAnswer), for the Discovery pages'
// tests: whole, with every list present ([] for none), as the wire promises.
import type { LatestScan, ShownResult, Edits, ScanAnswer } from '#lib/utils/api.ts';

/** A row's Edits with nothing changed. */
export function noEdits(over: Partial<Edits> = {}): Edits {
  return {
    name: '', url: '', description: '', icon: '', colour: '', textColour: '', iconBacking: '', awayUrl: '',
    checkTimeoutSeconds: 0, checkMustContain: '', upCodes: [], edited: false, ...over
  };
}

/** One result of the latest scan. */
export function shownResult(id: number, over: Partial<ShownResult> = {}): ShownResult {
  return {
    id, host: '10.0.0.5', hostName: '', port: 80, url: `http://10.0.0.5:80/r${id}`, detector: 'core/plex', confidence: 'high',
    category: 'other', name: `svc-${id}`, description: '', icon: '', pageIconUrl: '', httpCode: 200, server: '',
    nameSource: '', fileAddress: '', noSiteName: '', pathWord: false, paths: [], behind: [], choice: 'none',
    edits: noEdits(), added: false, pageIconHeld: false, certNotValid: false, notRecognised: false, ...over
  };
}

/** The latest scan: a finished Light scan of 10.0.0.0/24 unless told otherwise. */
export function latestScan(over: Partial<LatestScan> = {}): LatestScan {
  return {
    source: 'network', ranges: '10.0.0.0/24', intensity: 'light', state: 'complete', startedAt: '2026-11-12T10:00:00Z',
    finishedAt: '2026-11-12T10:05:00Z', progressTotal: 1, progressDone: 1, warningsLost: false, results: [], leftOut: [],
    slowHosts: [], fileEntries: [], fileGroupCounts: {}, warnings: [], icons: [], ...over
  };
}

/** GET /api/discovery/scan's answer for a scan (null: no scan has been run). */
export function scanAnswer(scan: LatestScan | null, over: Partial<ScanAnswer> = {}): ScanAnswer {
  return { scan: scan ?? undefined, ...over, ...(scan === null ? { scan: null as unknown as undefined } : {}) };
}
