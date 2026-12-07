import { ABOUT_LABEL } from '$lib/stores/latestVersion';

/** About HOPS's link to the issues page (AboutModal). */
export const REPORT_ISSUE_LABEL = 'Report issue';

/**
 * Where to report a fault in HOPS, in the one wording every "please report it" uses (review 3.6c list r18, R18-1; R29 7,
 * R5, tenet 12): the ⓘ in the top bar opens About HOPS, whose Report issue opens the issues page. The server's twin is
 * plainerr.ReportWhere, checked to be the same words (reportWhere.test.ts).
 */
export const REPORT_WHERE = `${ABOUT_LABEL} (the ⓘ in the top bar) › ${REPORT_ISSUE_LABEL}`;
