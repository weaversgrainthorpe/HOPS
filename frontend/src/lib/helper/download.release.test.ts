// @vitest-environment node
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { assetName, HELPER_TARGETS } from './download';

// The seven HOPS helper downloads are built into every HOPS binary people get:
// helper/scripts/build-release.sh <version> builds hops-helper-<version>-<suffix>, and
// scripts/build-helper-bundle.sh <version> gzips exactly those into the bundle HOPS embeds. Every
// build of HOPS for people runs it with the HOPS version: build.sh, build-rc.sh, deploy-local.sh,
// the release workflow and the Docker image. None of them publishes the helpers on GitHub.
const repo = resolve(__dirname, '../../../..');
const read = (p: string) => readFileSync(resolve(repo, p), 'utf8');
const buildScript = read('helper/scripts/build-release.sh');
const bundleScript = read('scripts/build-helper-bundle.sh');
const releaseYml = read('.github/workflows/release.yml');

describe('helper downloads match the bundle every HOPS build embeds', () => {
	it('build-release.sh builds exactly the seven downloads the pages offer', () => {
		const block = /targets=\(\n([\s\S]*?)\n\)/.exec(buildScript);
		expect(block, 'targets=( … ) in build-release.sh').not.toBeNull();
		const suffixes = block![1]
			.split('\n')
			.map((l) => l.trim().replace(/^"|"$/g, '').split(/\s+/).at(-1));
		expect(buildScript).toContain('out="$dist/hops-helper-${version}-${suffix}"');
		expect(suffixes.map((s) => `hops-helper-9.8.7-${s}`).sort()).toEqual(
			HELPER_TARGETS.map((t) => assetName('9.8.7', t)).sort()
		);
	});

	it('build-helper-bundle.sh bundles those seven, under the same names', () => {
		expect(bundleScript).toContain('"$REPO_DIR/helper/scripts/build-release.sh" "$version"');
		expect(bundleScript).toContain('name="hops-helper-${version}-${os}-${arch}${ext}"');
		const list = /for t in (.*); do/.exec(bundleScript);
		expect(list).not.toBeNull();
		const names = [...list![1].matchAll(/"(\w+) (\w+) (\S+)"/g)].map(
			([, os, arch, ext]) => `hops-helper-9.8.7-${os}-${arch}${ext === '-' ? '' : ext}`
		);
		expect(names.sort()).toEqual(HELPER_TARGETS.map((t) => assetName('9.8.7', t)).sort());
	});

	it('every HOPS build for people builds the bundle with the HOPS version before go build', () => {
		expect(read('scripts/build.sh')).toContain(`./scripts/build-helper-bundle.sh "$(tr -d '[:space:]' < VERSION)"`);
		expect(read('scripts/build-rc.sh')).toContain('"$REPO_DIR/scripts/build-helper-bundle.sh" "$version-$label"');
		// deploy-local: the HOPS version the binary reports (a dev deploy adds its build label to both).
		const deploy = read('scripts/deploy-local.sh');
		expect(deploy).toContain(`VERSION=$(tr -d '[:space:]' < "$BUILD_ROOT/VERSION")`);
		expect(deploy).toContain('"$BUILD_ROOT/scripts/build-helper-bundle.sh" "$VERSION"');
		expect(deploy).toContain('version.Prerelease=$DEV_LABEL');
		expect(read('Dockerfile')).toContain('./scripts/build-helper-bundle.sh "$v"');
	});

	it('release.yml embeds the bundle in every binary and attaches no helper to the release', () => {
		expect(releaseYml).toContain('version=${tag#v}');
		expect(releaseYml).toContain('scripts/build-helper-bundle.sh "${{ needs.meta.outputs.version }}"');
		expect(releaseYml).toContain('name: helper-bundle');
		expect(releaseYml).toContain('path: backend/internal/helperbundle/bundle');
		expect(releaseYml).toMatch(/needs: \[meta, test, build-frontend, helper\]/);
		// Only hops-* artifacts become release assets; the bundle is named otherwise.
		expect(releaseYml).toContain('pattern: hops-*');
		expect(releaseYml).not.toContain('helper/dist/hops-helper-*');
	});
});
