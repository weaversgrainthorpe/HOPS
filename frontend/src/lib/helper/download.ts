// Which HOPS helper download fits this computer, and where it is.
//
// The helper binaries are GitHub release assets of this HOPS version (never
// part of the HOPS server: the Pi Zero tenet), named as
// helper/scripts/build-release.sh names them:
// hops-helper-<version>-<os>-<arch>[.exe].
//
// Browsers say little about the processor, so a guess is only ever "sure"
// when the browser's client hints say it (Chromium's
// getHighEntropyValues(['architecture', 'bitness']), which needs a secure
// context: absent on HOPS over plain http). The user agent alone is a guess:
// Chromium says "Linux x86_64" and "Win64; x64" whatever the processor (user-
// agent reduction); Firefox names the Linux processor (aarch64, armv7l). The
// page shows every download for the system, preselects the likely one as
// "probably", and says how to check (uname -m, Windows' System type).

export type HelperOS = 'windows' | 'linux' | 'darwin';
export type HelperArch = 'amd64' | 'arm64' | 'armv7';

export interface HelperTarget {
	os: HelperOS;
	arch: HelperArch;
	/** What the page calls the download: "Windows (x64)". */
	label: string;
	/** The processor choice, worded for people: "x86-64: most PCs and laptops". */
	choice: string;
}

export const HELPER_TARGETS: readonly HelperTarget[] = [
	{ os: 'windows', arch: 'amd64', label: 'Windows (x64)', choice: 'x64: most PCs and laptops' },
	{ os: 'windows', arch: 'arm64', label: 'Windows (Arm)', choice: 'Arm: Arm laptops, such as Snapdragon ones' },
	{ os: 'linux', arch: 'amd64', label: 'Linux (x86-64)', choice: 'x86-64: most PCs and laptops' },
	{ os: 'linux', arch: 'arm64', label: 'Linux (Arm 64-bit)', choice: 'Arm 64-bit: Raspberry Pi 4/5 on a 64-bit OS, Arm laptops' },
	{ os: 'linux', arch: 'armv7', label: 'Linux (Arm 32-bit)', choice: 'Arm 32-bit: older Raspberry Pi OS' },
	{ os: 'darwin', arch: 'amd64', label: 'macOS (Intel)', choice: 'Intel: older Macs (Processor says Intel)' },
	{ os: 'darwin', arch: 'arm64', label: 'macOS (Apple silicon)', choice: 'Apple silicon: M1 and later (Chip says Apple)' }
];

/** How to check the processor yourself, per system. */
export const PROCESSOR_HINT: Record<HelperOS, string> = {
	linux:
		'Not sure? Run uname -m: x86_64 → x86-64, aarch64 → Arm 64-bit, armv7l → Arm 32-bit (i686 is 32-bit x86, which has no HOPS helper).',
	windows: 'Not sure? Open Settings › System › About: “System type” says x64-based or ARM-based.',
	darwin: 'Not sure? Open the Apple menu › About This Mac: “Chip” says Apple M… (Apple silicon), “Processor” says Intel.'
};

const RELEASES = 'https://github.com/weaversgrainthorpe/HOPS/releases/download';

export function assetName(version: string, t: Pick<HelperTarget, 'os' | 'arch'>): string {
	return `hops-helper-${version}-${t.os}-${t.arch}${t.os === 'windows' ? '.exe' : ''}`;
}

export function downloadUrl(version: string, t: Pick<HelperTarget, 'os' | 'arch'>): string {
	return `${RELEASES}/v${version}/${assetName(version, t)}`;
}

/** The terminal line that makes a Linux download runnable and starts it (browsers drop the exec bit). */
export function linuxCommand(version: string, t: Pick<HelperTarget, 'os' | 'arch'>): string {
	const file = `~/Downloads/${assetName(version, t)}`;
	return `chmod +x ${file} && ${file}`;
}

export function targetsFor(os: HelperOS): HelperTarget[] {
	return HELPER_TARGETS.filter((t) => t.os === os);
}

export function findTarget(os: HelperOS, arch: HelperArch): HelperTarget {
	return HELPER_TARGETS.find((t) => t.os === os && t.arch === arch) ?? targetsFor(os)[0];
}

export interface DetectInput {
	userAgent: string;
	/** navigator.userAgentData.platform, where the browser has it. */
	uaPlatform?: string;
	/** Client hints (getHighEntropyValues): "x86" or "arm". */
	architecture?: string;
	/** Client hints: "64" or "32". */
	bitness?: string;
}

export interface Detected {
	os: HelperOS | undefined;
	arch: HelperArch | undefined;
	/** True only when the browser's client hints said the processor; otherwise `arch` is a guess. */
	sure: boolean;
	/** A processor there is no HOPS helper for (then `arch` is undefined): "32-bit x86". */
	unsupported?: string;
}

const X86_32 = '32-bit x86';

function hinted(architecture?: string, bitness?: string): HelperArch | undefined {
	if (architecture === 'x86') return bitness === '32' ? undefined : 'amd64'; // 32-bit: detectTarget says unsupported
	if (architecture === 'arm') return bitness === '32' ? 'armv7' : 'arm64';
	return undefined;
}

export function detectTarget(d: DetectInput): Detected {
	const ua = d.userAgent;
	let os: HelperOS | undefined;
	if (d.uaPlatform === 'Windows' || (!d.uaPlatform && /Windows NT/.test(ua))) os = 'windows';
	else if (d.uaPlatform === 'Linux' || (!d.uaPlatform && /\bLinux\b/.test(ua) && !/Android/.test(ua))) os = 'linux';
	if (!os) return { os: undefined, arch: undefined, sure: false };

	if (d.architecture === 'x86' && d.bitness === '32') return { os, arch: undefined, sure: true, unsupported: X86_32 };
	const fromHints = hinted(d.architecture, d.bitness);
	if (fromHints) return { os, arch: fromHints, sure: true };
	// The user agent: only ever "probably" (Chromium freezes it to x86_64 / x64).
	if (os === 'linux') {
		if (/aarch64|arm64/i.test(ua)) return { os, arch: 'arm64', sure: false };
		if (/armv[78]l|armv7/i.test(ua)) return { os, arch: 'armv7', sure: false };
		if (/\bi[3-6]86\b/.test(ua) && !/x86_64|amd64/i.test(ua)) return { os, arch: undefined, sure: false, unsupported: X86_32 };
	}
	return { os, arch: 'amd64', sure: false };
}
