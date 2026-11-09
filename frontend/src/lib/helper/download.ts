// Which HOPS helper download fits this computer, and where it is.
//
// The helper binaries are GitHub release assets of this HOPS version (never
// part of the HOPS server: the Pi Zero tenet), named as
// helper/scripts/build-release.sh names them:
// hops-helper-<version>-<os>-<arch>[.exe].
//
// Browsers say little about the processor. Linux user agents name it
// (x86_64, aarch64, armv7l); Windows ones say "Win64; x64" even on Arm, so a
// Windows guess is only sure when the browser gives client hints
// (Chromium: architecture + bitness). An unsure guess is said to be one on
// the page, which also lists every download for that system.

export type HelperOS = 'windows' | 'linux';
export type HelperArch = 'amd64' | 'arm64' | 'armv7';

export interface HelperTarget {
	os: HelperOS;
	arch: HelperArch;
	/** What the page calls it: "Windows (x64)". */
	label: string;
}

export const HELPER_TARGETS: readonly HelperTarget[] = [
	{ os: 'windows', arch: 'amd64', label: 'Windows (x64)' },
	{ os: 'windows', arch: 'arm64', label: 'Windows (Arm)' },
	{ os: 'linux', arch: 'amd64', label: 'Linux (x64)' },
	{ os: 'linux', arch: 'arm64', label: 'Linux (Arm 64-bit)' },
	{ os: 'linux', arch: 'armv7', label: 'Linux (Arm 32-bit, armv7)' }
];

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
	/** False when the processor is a guess. */
	sure: boolean;
}

function hinted(architecture?: string, bitness?: string): HelperArch | undefined {
	if (architecture === 'x86') return bitness === '32' ? undefined : 'amd64';
	if (architecture === 'arm') return bitness === '32' ? 'armv7' : 'arm64';
	return undefined;
}

export function detectTarget(d: DetectInput): Detected {
	const ua = d.userAgent;
	let os: HelperOS | undefined;
	if (d.uaPlatform === 'Windows' || (!d.uaPlatform && /Windows NT/.test(ua))) os = 'windows';
	else if (d.uaPlatform === 'Linux' || (!d.uaPlatform && /\bLinux\b/.test(ua) && !/Android/.test(ua))) os = 'linux';
	if (!os) return { os: undefined, arch: undefined, sure: false };

	const fromHints = hinted(d.architecture, d.bitness);
	if (fromHints) return { os, arch: fromHints, sure: true };
	if (os === 'linux') {
		if (/aarch64|arm64/i.test(ua)) return { os, arch: 'arm64', sure: true };
		if (/armv[78]l|armv7/i.test(ua)) return { os, arch: 'armv7', sure: true };
		if (/x86_64|amd64|x64/i.test(ua)) return { os, arch: 'amd64', sure: true };
	}
	return { os, arch: 'amd64', sure: false };
}
