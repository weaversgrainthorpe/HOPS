import * as path from 'node:path';
import * as fs from 'node:fs';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';

// Test-harness-only switch (NOT an app setting): HOPS_TEST_BUILD=release runs the suite against the real
// release binary (scripts/build.sh: UI embedded, no -tags dev, no --frontend flag). Default is the dev
// build (backend/hops-testdev, UI served from frontend/build).
export const RELEASE = process.env.HOPS_TEST_BUILD === 'release';
const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');

/**
 * No test may contact GitHub: turn off "Check GitHub for a newer HOPS" (Settings › Global settings ›
 * Server) in a data folder before its HOPS starts. Adds to whatever the spec seeded (port etc.).
 */
export function seedNoGitHubCheck(dataDir: string): void {
	fs.mkdirSync(dataDir, { recursive: true });
	execFileSync('python3', ['-I', '-c', `
import sqlite3, sys
c = sqlite3.connect(sys.argv[1])
c.execute("CREATE TABLE IF NOT EXISTS app_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL, updated_at DATETIME DEFAULT CURRENT_TIMESTAMP)")
c.execute("INSERT OR REPLACE INTO app_settings(key, value) VALUES('updates.check_github', 'false')")
c.commit()
`, path.join(dataDir, 'hops.db')]);
}

/** Command + args for a spec that spawns its own HOPS (with the GitHub version check off: seedNoGitHubCheck). */
export function hopsCommand(dataDir: string): [string, string[]] {
	seedNoGitHubCheck(dataDir);
	const base = ['--data', dataDir, '--host', '127.0.0.1'];
	if (RELEASE) return [path.join(REPO, 'backend/hops'), base];
	// --no-lan-multicast: Discovery sends no mDNS/SSDP onto the real LAN from a test run.
	return [path.join(REPO, 'backend/hops-testdev'), [...base, '--frontend', path.join(REPO, 'frontend/build'), '--no-lan-multicast']];
}

/** Specs that truly need the dev build skip visibly in release mode (never silently). */
export const DEV_ONLY_REASON = 'needs the -tags dev build (--frontend flag); not applicable to the release binary';
