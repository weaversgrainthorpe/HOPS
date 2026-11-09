// HelperError and its messages, shared by the HOPS helper client and its
// per-browser token store (kept here so the two don't import each other).
//
// Every code has its own message, worded for HOPS users. The helper's own
// detail (its `reason`, e.g. "No answer came within 2 minutes.") is kept apart
// in `reason`, so a page can show the message and, under it, the reason.

/** Where this browser stands with the HOPS helper on this computer. */
export type HelperState =
	| 'checking'
	| 'not-found'
	| 'blocked'
	| 'found-not-connected'
	| 'connected'
	| 'unsupported-os'
	/** A phone or tablet (iPad included): there is no HOPS helper for it. */
	| 'unsupported-device'
	| 'wrong-app'
	/** A HOPS helper answered, but too old for this HOPS. */
	| 'helper-outdated'
	/** Something answers like the HOPS helper but couldn't prove it's the one this browser connected to. */
	| 'unverified-helper';

/** Error codes the helper itself sends as {"error": code}. */
export type HelperApiErrorCode =
	| 'denied'
	| 'not-connected'
	| 'origin-not-allowed'
	| 'cancelled'
	| 'busy'
	| 'own-folder'
	| 'could-not-ask'
	| 'could-not-save'
	| 'could-not-list'
	| 'no-folder'
	| 'could-not-open'
	| 'bad-request'
	| 'no-such-run'
	| 'internal'
	| 'bad-host'
	| 'bad-origin'
	| 'unknown-connection'
	| 'rate-limited';

export type HelperErrorCode =
	| HelperState
	| HelperApiErrorCode
	/** An answer HOPS didn't understand (an unknown error, a bad shape). */
	| 'http'
	/** This browser won't let HOPS keep its connection (site storage blocked). */
	| 'storage-unavailable'
	/** A run's output stream couldn't be picked up again. */
	| 'stream-lost'
	/** The helper took the request but gave no answer in time. */
	| 'no-answer'
	/** The page failed while showing a run's output (a HOPS fault, not the helper's). */
	| 'display-failed';

export const HELPER_ERROR_MESSAGES: Record<HelperErrorCode, string> = {
	checking: 'Still looking for the HOPS helper on this computer.',
	'not-found':
		"HOPS can't find the HOPS helper on this computer. Check it's installed and running, then try again.",
	blocked:
		'Your browser stopped HOPS from reaching the HOPS helper on this computer. Allow this HOPS address to reach this computer (local network access) in your browser, then try again.',
	'found-not-connected':
		"The HOPS helper is running, but this browser isn't connected to it yet. Choose Connect, then Allow in the HOPS helper's window.",
	connected: 'This browser is already connected to the HOPS helper.',
	'unsupported-os': "The HOPS helper isn't available for macOS yet.",
	'unsupported-device':
		"The HOPS helper isn't available on this device. It runs on Windows and Linux computers.",
	'wrong-app':
		"Another program is answering where the HOPS helper should be. Close that program, or restart the HOPS helper so it picks a free port.",
	'helper-outdated':
		'This HOPS needs a newer HOPS helper. Download the latest one from the HOPS helper page and install it over this one.',
	'unverified-helper':
		"A program on this computer is answering as the HOPS helper but couldn't prove it's the one this browser connected to, so HOPS didn't trust it. Restart the HOPS helper; if this keeps happening, check what else is running.",
	'unknown-connection': "The HOPS helper doesn't know this browser's connection. Connect again.",
	'rate-limited': 'This HOPS address asked the HOPS helper too often. Wait a minute, then try again.',
	denied:
		"Deny was chosen in the HOPS helper's window, so this browser isn't connected. Wait a few seconds, then try again and choose Allow.",
	'not-connected': 'This browser is no longer connected to the HOPS helper. Connect again to carry on.',
	'origin-not-allowed':
		"The HOPS helper doesn't recognise this HOPS address. Connect this browser to the HOPS helper again.",
	cancelled: 'No folder was chosen, so the HOPS actions folder is unchanged.',
	http: "The HOPS helper gave an answer HOPS didn't understand. Updating the HOPS helper may fix this.",
	busy: 'A HOPS helper window is already open on this computer. Answer it, or try again once it has closed.',
	'own-folder': "That folder can't be the HOPS actions folder. Choose another one.",
	'could-not-ask': "The HOPS helper couldn't show its window on this computer.",
	'could-not-save': "The HOPS helper couldn't save its settings on this computer.",
	'could-not-list': "The HOPS helper couldn't read the HOPS actions folder.",
	'no-folder': 'The HOPS actions folder is missing, or none is set.',
	'could-not-open': "The HOPS helper couldn't open the HOPS actions folder.",
	'bad-request': 'The HOPS helper turned the request down as not valid.',
	'no-such-run': 'The HOPS helper no longer has this run. Finished runs are kept for 10 minutes.',
	internal: 'Something went wrong inside the HOPS helper.',
	'bad-host': 'The HOPS helper refused a request that came through an unexpected address.',
	'bad-origin': 'The HOPS helper can only connect to a HOPS page opened over http or https.',
	'storage-unavailable':
		"This browser won't let HOPS remember its connection to the HOPS helper. Allow site data for this HOPS address (private windows often block it), then reload.",
	'no-answer':
		"The HOPS helper didn't answer in time. It may still be doing what was asked, so check before trying again.",
	'display-failed':
		"HOPS couldn't show this run's output. The script carries on in the HOPS helper; reload the page to see it again.",
	'stream-lost':
		"HOPS lost touch with the HOPS helper while showing this run's output. The script may still be running."
};

export class HelperError extends Error {
	readonly code: HelperErrorCode;
	/** The helper's (or browser's) own detail, if any; shown under the message. */
	readonly reason?: string;
	/** HTTP status, when the error came from an HTTP answer. */
	readonly status?: number;
	/**
	 * Only on a failed disconnect(): whether this browser did forget its connection (true: only
	 * telling the helper failed; false: the browser couldn't forget it). Undefined elsewhere.
	 */
	connectionForgotten?: boolean;
	/**
	 * The search for the helper behind this error found no answer at all while the browser may have been
	 * asking the person (Local Network Access): show BROWSER_PROMPT_HINT with it.
	 */
	promptPossible?: boolean;
	/** This browser holds a connection to a helper (it was connected before): the helper isn't running now, say. */
	wasConnected?: boolean;

	constructor(code: HelperErrorCode, reason?: string, status?: number) {
		super(HELPER_ERROR_MESSAGES[code]);
		this.name = 'HelperError';
		this.code = code;
		if (reason) this.reason = reason;
		if (status !== undefined) this.status = status;
	}
}
