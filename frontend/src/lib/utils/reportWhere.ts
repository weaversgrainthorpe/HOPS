/** The About HOPS button's name (Navbar, re-exported by stores/latestVersion). This file imports nothing, so the error
 * words (utils/errors.ts, utils/answerText.ts) can use its constants without an import cycle. */
export const ABOUT_LABEL = 'About HOPS';

/** About HOPS's link to the issues page (AboutModal). */
export const REPORT_ISSUE_LABEL = 'Report issue';

/** The issues page's address, for a page that gives it as a link because About HOPS may not open there. */
export const ISSUES_ADDRESS = 'github.com/weaversgrainthorpe/HOPS/issues';

/**
 * Where About HOPS is opened, said one way everywhere (review 3.6c list r19, R19-1; R5, tenet 12): its ⓘ button is in
 * the top bar, and moves into the bar's ☰ menu when the bar is short of room (Navbar's helpInMenu). The server's twin
 * is plainerr.AboutButtonWhere, checked to be the same words (reportWhere.test.ts). ABOUT_ICON_WHERE is the place
 * itself, typed once (plainerr.AboutIconWhere).
 */
export const ABOUT_ICON_WHERE = 'ⓘ in the top bar';
export const ABOUT_BUTTON_WHERE = `the ${ABOUT_ICON_WHERE}, or in its ☰ menu`;

/**
 * Where to report a fault in HOPS, in the one wording every "please report it" uses (review 3.6c list r18, R18-1; r19,
 * R19-1; R29 7, R5, tenet 12): About HOPS's Report issue opens the issues page. A request joins it with " in ", never a
 * colon. The server's twin is plainerr.ReportWhere, checked to be the same words (reportWhere.test.ts).
 */
export const REPORT_WHERE = `${ABOUT_LABEL} (${ABOUT_BUTTON_WHERE}) › ${REPORT_ISSUE_LABEL}`;

/**
 * HOPS's one data-folder sentence, in what-to-do words (review 3.6e-g H6; R29, tenet 12): that HOPS must be able to use
 * its data folder, and where About HOPS says where it is (DATA_FOLDER_WHERE, shortened: owner, 2026-12-10, review
 * 3.6e-h). DATA_FOLDER_CHECK_SENTENCE starts a sentence. The server's twins are plainerr.DataFolderWhere,
 * DataFolderCheck and DataFolderCheckSentence, checked to be the same words (dataFolderCheck.test.ts).
 */
export const DATA_FOLDER_WHERE = `(${ABOUT_LABEL}, ${ABOUT_ICON_WHERE}, shows where)`;
export const DATA_FOLDER_CHECK = `check that HOPS can use its data folder ${DATA_FOLDER_WHERE}`;
export const DATA_FOLDER_CHECK_SENTENCE = `C${DATA_FOLDER_CHECK.slice(1)}`;

/**
 * Where HOPS's log on its own computer is found, said one way (review R27-3): the Installation & Deployment Guide's Logs
 * section has the commands, so no screen shows them. The server's twin is plainerr.LogFileWhere (reportWhere.test.ts).
 */
export const LOG_FILE_WHERE = 'Logs, in Installation & Deployment: the details, says where it is';

/**
 * Where HOPS's log is, for a report asked for on the can't-start page, where Settings › Logs can't be opened (review
 * R24-4): the failure's cause is only in that log. The server's twin is plainerr.ReportWithLogFile (reportWhere.test.ts).
 */
export const REPORT_WITH_LOG_FILE = `with HOPS's log: ${LOG_FILE_WHERE}`;

/**
 * The one request for a report where Settings › Logs can't be opened (signing in failed; review R27-3): About HOPS
 * opens from the top bar when signed out too, and the log is the one on HOPS's computer. The server's twin is
 * plainerr.IfItKeepsHappeningWithLogFile (reportWhere.test.ts).
 */
export const IF_IT_KEEPS_HAPPENING_WITH_LOG_FILE = `if it keeps happening, please report it in ${REPORT_WHERE}, ${REPORT_WITH_LOG_FILE}`;

/**
 * Where a failure's technical reason is, said one way everywhere (review R24-10, tenet 12): Settings › Logs keeps HOPS's
 * log lines only until HOPS next restarts, so the words say so. The server's twin is plainerr.LogsHaveReason
 * (reportWhere.test.ts).
 */
export const LOGS_HAVE_REASON = 'Settings › Logs has the technical reason, until HOPS next restarts';

/**
 * The one request for a report after a step the reader can take (review R26-4, tenet 12): "see Settings › Logs" named
 * nothing to do, and the lines are gone at the next restart. The server's twin is plainerr.IfItKeepsHappening
 * (reportWhere.test.ts).
 */
export const IF_IT_KEEPS_HAPPENING = `if it keeps happening, please report it in ${REPORT_WHERE}, with what Settings › Logs shows (until HOPS next restarts)`;

/**
 * What to do after a fault in the page itself (not in an answer of HOPS's), while HOPS is still on screen, so About HOPS opens:
 * the fault is only in the browser's console, never in HOPS's log, so the report says what was clicked and Settings ›
 * Logs isn't named (Tasks 9.36, 9.25). The fault page, where About HOPS may not open, links the address (+error.svelte).
 * `unsaved`: the dashboard being edited has unsaved changes, which a reload would lose.
 */
export const afterPageFault = (unsaved: boolean): string =>
  `${unsaved ? 'Save your changes, then reload' : 'Reload'} the page and try again. If it keeps happening, please report it in ${REPORT_WHERE}, saying what you clicked.`;
