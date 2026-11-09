// @vitest-environment node
import { describe, it, expect } from 'vitest';
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { assetName, HELPER_TARGETS } from './download';

// The page's download links must name exactly the files the release publishes:
// helper/scripts/build-release.sh <version> builds hops-helper-<version>-<suffix>,
// release.yml runs it with the tag's version (vX.Y.Z → X.Y.Z), uploads helper/dist/hops-helper-*
// as an artifact and attaches every artifacts/hops-* file under its own name to the vX.Y.Z release.
const repo = resolve(__dirname, '../../../..');
const buildScript = readFileSync(resolve(repo, 'helper/scripts/build-release.sh'), 'utf8');
const releaseYml = readFileSync(resolve(repo, '.github/workflows/release.yml'), 'utf8');

describe('helper downloads match the release', () => {
	it('build-release.sh builds exactly the five assets the page links to', () => {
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

	it('release.yml builds them with the tag version, uploads them, and attaches them under the same names', () => {
		expect(releaseYml).toContain('version=${tag#v}');
		expect(releaseYml).toContain('helper/scripts/build-release.sh "${{ needs.meta.outputs.version }}"');
		expect(releaseYml).toContain('path: helper/dist/hops-helper-*');
		expect(releaseYml).toMatch(/needs: \[[^\]]*\bhelper\b[^\]]*\]/);
		expect(releaseYml).toContain('for binary in artifacts/hops-*; do');
		expect(releaseYml).toContain('cp "$binary" "packages/${filename}"');
		expect(releaseYml).toContain('files: packages/*');
	});
});
