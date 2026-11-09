import { describe, it, expect } from 'vitest';
import { assetName, detectTarget, downloadUrl, HELPER_TARGETS, linuxCommand, targetsFor } from './download';

const WIN_CHROME =
	'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';
const WIN_FIREFOX = 'Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:133.0) Gecko/20100101 Firefox/133.0';
const LINUX_X64 = 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';
const LINUX_ARM64 = 'Mozilla/5.0 (X11; Linux aarch64; rv:128.0) Gecko/20100101 Firefox/128.0';
const LINUX_ARMV7 = 'Mozilla/5.0 (X11; Linux armv7l) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36';
const MAC = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15';

describe('helper downloads', () => {
	it('names each asset as the release does: hops-helper-<version>-<os>-<arch>[.exe]', () => {
		expect(HELPER_TARGETS.map((t) => assetName('3.2.0', t))).toEqual([
			'hops-helper-3.2.0-windows-amd64.exe',
			'hops-helper-3.2.0-windows-arm64.exe',
			'hops-helper-3.2.0-linux-amd64',
			'hops-helper-3.2.0-linux-arm64',
			'hops-helper-3.2.0-linux-armv7'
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
	});

	describe('detectTarget', () => {
		it('Windows from the user agent: x64, but not sure (Windows on Arm browsers say x64 too)', () => {
			expect(detectTarget({ userAgent: WIN_CHROME })).toEqual({ os: 'windows', arch: 'amd64', sure: false });
			expect(detectTarget({ userAgent: WIN_FIREFOX })).toEqual({ os: 'windows', arch: 'amd64', sure: false });
		});

		it('Windows with the browser saying the processor (Chromium client hints) is sure', () => {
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

		it('Linux from the user agent', () => {
			expect(detectTarget({ userAgent: LINUX_X64 })).toEqual({ os: 'linux', arch: 'amd64', sure: true });
			expect(detectTarget({ userAgent: LINUX_ARM64 })).toEqual({ os: 'linux', arch: 'arm64', sure: true });
			expect(detectTarget({ userAgent: LINUX_ARMV7 })).toEqual({ os: 'linux', arch: 'armv7', sure: true });
		});

		it('Linux with an unknown processor: x64 as a guess, not sure', () => {
			expect(detectTarget({ userAgent: 'Mozilla/5.0 (X11; Linux)' })).toEqual({ os: 'linux', arch: 'amd64', sure: false });
		});

		it('Linux client hints: arm 32-bit is armv7, arm 64-bit is arm64', () => {
			expect(detectTarget({ userAgent: 'x', uaPlatform: 'Linux', architecture: 'arm', bitness: '32' })).toEqual({
				os: 'linux',
				arch: 'armv7',
				sure: true
			});
			expect(detectTarget({ userAgent: 'x', uaPlatform: 'Linux', architecture: 'arm', bitness: '64' })).toEqual({
				os: 'linux',
				arch: 'arm64',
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
