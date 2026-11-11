import { describe, it, expect } from 'vitest';
import { assetName, detectTarget, downloadUrl, HELPER_TARGETS, linuxCommand, targetsFor } from './download';

const WIN_CHROME =
	'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';
const WIN_FIREFOX = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:133.0) Gecko/20100101 Firefox/133.0';
const LINUX_X64 = 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';
const LINUX_ARM64 = 'Mozilla/5.0 (X11; Linux aarch64; rv:128.0) Gecko/20100101 Firefox/128.0';
const LINUX_ARMV7 = 'Mozilla/5.0 (X11; Linux armv7l; rv:115.0) Gecko/20100101 Firefox/115.0';
const MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15';

describe('helper downloads', () => {
	it('names each asset as the release does: hops-helper-<version>-<os>-<arch>[.exe]', () => {
		expect(HELPER_TARGETS.map((t) => assetName('3.2.0', t))).toEqual([
			'hops-helper-3.2.0-windows-amd64.exe',
			'hops-helper-3.2.0-windows-arm64.exe',
			'hops-helper-3.2.0-linux-amd64',
			'hops-helper-3.2.0-linux-arm64',
			'hops-helper-3.2.0-linux-armv7',
			'hops-helper-3.2.0-darwin-amd64',
			'hops-helper-3.2.0-darwin-arm64'
		]);
	});

	it("links to this HOPS version's GitHub release", () => {
		const t = HELPER_TARGETS.find((x) => x.os === 'linux' && x.arch === 'arm64')!;
		expect(downloadUrl('3.2.0', t)).toBe(
			'https://github.com/weaversgrainthorpe/HOPS/releases/download/v3.2.0/hops-helper-3.2.0-linux-arm64'
		);
	});

	it('the Linux command makes the download runnable, then runs it (no curl | sh)', () => {
		const t = HELPER_TARGETS.find((x) => x.os === 'linux' && x.arch === 'amd64')!;
		expect(linuxCommand('3.2.0', t)).toBe(
			'chmod +x ~/Downloads/hops-helper-3.2.0-linux-amd64 && ~/Downloads/hops-helper-3.2.0-linux-amd64'
		);
	});

	it('targetsFor lists one system only', () => {
		expect(targetsFor('windows').map((t) => t.arch)).toEqual(['amd64', 'arm64']);
		expect(targetsFor('linux').map((t) => t.arch)).toEqual(['amd64', 'arm64', 'armv7']);
		expect(targetsFor('darwin').map((t) => t.arch)).toEqual(['amd64', 'arm64']);
	});

	it('labels each processor plainly', () => {
		expect(HELPER_TARGETS.map((t) => [t.label, t.choice])).toEqual([
			['Windows (x64)', 'x64: most PCs and laptops'],
			['Windows (Arm)', 'Arm: Arm laptops, such as Snapdragon ones'],
			['Linux (x86-64)', 'x86-64: most PCs and laptops'],
			['Linux (Arm 64-bit)', 'Arm 64-bit: Raspberry Pi 4/5 on a 64-bit OS, Arm laptops'],
			['Linux (Arm 32-bit)', 'Arm 32-bit: older Raspberry Pi OS'],
			['macOS (Intel)', 'Intel: older Macs (Processor says Intel)'],
			['macOS (Apple silicon)', 'Apple silicon: M1 and later (Chip says Apple)']
		]);
	});

	describe('detectTarget: sure only when client hints say so', () => {
		it('Windows from the user agent: x64, probably (Windows on Arm browsers say x64 too)', () => {
			expect(detectTarget({ userAgent: WIN_CHROME })).toEqual({ os: 'windows', arch: 'amd64', sure: false });
			expect(detectTarget({ userAgent: WIN_FIREFOX })).toEqual({ os: 'windows', arch: 'amd64', sure: false });
		});

		it('Windows with client hints (Chromium on https) is sure', () => {
			expect(detectTarget({ userAgent: WIN_CHROME, uaPlatform: 'Windows', architecture: 'x86', bitness: '64' })).toEqual({
				os: 'windows',
				arch: 'amd64',
				sure: true
			});
			expect(detectTarget({ userAgent: WIN_CHROME, uaPlatform: 'Windows', architecture: 'arm', bitness: '64' })).toEqual({
				os: 'windows',
				arch: 'arm64',
				sure: true
			});
		});

		it('Chromium on Linux always says x86_64 (user-agent reduction): probably x86-64, never sure', () => {
			expect(detectTarget({ userAgent: LINUX_X64 })).toEqual({ os: 'linux', arch: 'amd64', sure: false });
		});

		it("Firefox on Linux names the processor: that's the likely one, but still not sure", () => {
			expect(detectTarget({ userAgent: LINUX_ARM64 })).toEqual({ os: 'linux', arch: 'arm64', sure: false });
			expect(detectTarget({ userAgent: LINUX_ARMV7 })).toEqual({ os: 'linux', arch: 'armv7', sure: false });
			expect(detectTarget({ userAgent: 'Mozilla/5.0 (X11; Linux)' })).toEqual({ os: 'linux', arch: 'amd64', sure: false });
		});

		it('32-bit x86 has no HOPS helper: said plainly, never offered as x86-64', () => {
			expect(detectTarget({ userAgent: WIN_CHROME, uaPlatform: 'Windows', architecture: 'x86', bitness: '32' })).toEqual({
				os: 'windows',
				arch: undefined,
				sure: true,
				unsupported: '32-bit x86'
			});
			expect(detectTarget({ userAgent: LINUX_X64, uaPlatform: 'Linux', architecture: 'x86', bitness: '32' })).toEqual({
				os: 'linux',
				arch: undefined,
				sure: true,
				unsupported: '32-bit x86'
			});
			// Firefox on 32-bit Linux names it in the user agent: probably, not sure.
			expect(detectTarget({ userAgent: 'Mozilla/5.0 (X11; Linux i686; rv:128.0) Gecko/20100101 Firefox/128.0' })).toEqual({
				os: 'linux',
				arch: undefined,
				sure: false,
				unsupported: '32-bit x86'
			});
		});

		it('Linux client hints are sure: arm 32-bit is armv7, arm 64-bit is arm64, x86 64-bit is x86-64', () => {
			expect(detectTarget({ userAgent: LINUX_X64, uaPlatform: 'Linux', architecture: 'arm', bitness: '32' })).toEqual({
				os: 'linux',
				arch: 'armv7',
				sure: true
			});
			expect(detectTarget({ userAgent: LINUX_X64, uaPlatform: 'Linux', architecture: 'arm', bitness: '64' })).toEqual({
				os: 'linux',
				arch: 'arm64',
				sure: true
			});
			expect(detectTarget({ userAgent: LINUX_X64, uaPlatform: 'Linux', architecture: 'x86', bitness: '64' })).toEqual({
				os: 'linux',
				arch: 'amd64',
				sure: true
			});
		});

		it('another system is unknown (the page lists every download)', () => {
			expect(detectTarget({ userAgent: MAC })).toEqual({ os: undefined, arch: undefined, sure: false });
			expect(detectTarget({ userAgent: 'Mozilla/5.0 (X11; CrOS x86_64 14541.0.0)' })).toEqual({
				os: undefined,
				arch: undefined,
				sure: false
			});
		});
	});
});
