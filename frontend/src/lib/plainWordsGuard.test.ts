// Plain-words batch L guard (Task 72, plain-words-audit-2.md "Cheap grep guards"): cheap checks so the
// worst kinds of wording don't come back. The standard is TENETS.md tenet 12, "Plain words".
import { describe, it, expect } from 'vitest';
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { guardCoverage } from '../../test-support/guardCoverage';

const SRC = resolve(process.cwd(), 'src');

function shippedFiles(dir: string): string[] {
  const out: string[] = [];
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) out.push(...shippedFiles(p));
    else if (/\.(svelte|ts)$/.test(name) && !/\.test\.ts$/.test(name) && !/offline-bundle|icon-names/.test(name)) out.push(p);
  }
  return out;
}
/** Each shipped file's lines that aren't comments (a comment may name a phrase to explain it). */
const shipped = shippedFiles(SRC).map((p) => ({
  p: p.slice(SRC.length + 1),
  code: readFileSync(p, 'utf8')
    .split('\n')
    .filter((l) => !/^\s*(\/\/|\*|\/\*|<!--)/.test(l))
    .map((l) => l.replace(/\s\/\/ .*$/, ''))
    .join('\n')
}));

describe('plain words (batch L)', () => {
  it('1.1: one sentence when HOPS gives no words (NO_REASON in utils/errors.ts), never its own fallback', () => {
    for (const { p, code } of shipped) {
      if (p === 'lib/utils/errors.ts') continue;
      expect(code, p).not.toMatch(/['"`]the request failed['"`]|['"`][^'"`]*HOPS gave no reason|['"`]no reason given['"`]/);
    }
  });
  it('1.2: no "Something went wrong", "An error occurred" or "unexpected … response"', () => {
    for (const { p, code } of shipped) {
      expect(code, p).not.toMatch(/Something went wrong|An error occurred|unexpected [a-z ]*response/i);
    }
  });
  it('1.4: a developer refusal is turned into the plain sentence by its code, wherever HOPS answers', () => {
    for (const rel of ['lib/utils/api.ts', 'lib/utils/answerText.ts', 'lib/utils/uploadLimits.ts']) {
      expect(readFileSync(join(SRC, rel), 'utf8'), rel).toMatch(/developerRefusalText\(/);
    }
  });
  it('7: no internal words in what the pages say', () => {
    const banned = /['"`>][^'"`<]*\b(Frontend|Backend|HTTP [45]xx|lose my draft|favicon hash|Favicon hash|stored configuration|whole database|backup ceiling|the ceiling|restore journal|staged restore|Watch these|Not watchable)\b/;
    for (const { p, code } of shipped) {
      const m = banned.exec(code);
      expect(m?.[0] ?? '', p).toBe('');
    }
  });
  it('7.1: the scan pages never name scan tools (ARP, mDNS, UPnP, SNMP…) in what they say', () => {
    for (const rel of ['routes/settings/discovery/+page.svelte']) {
      const { code } = shipped.find((f) => f.p === rel)!;
      const markup = code.slice(code.indexOf('</script>'));
      expect(markup, rel).not.toMatch(/\b(ARP|mDNS|SSDP|UPnP|SNMP|AXFR)\b/);
    }
  });
});

describe('plain words on the server (batch L)', () => {
  const go = (rel: string) => readFileSync(resolve(process.cwd(), '../backend/internal', rel), 'utf8');
  it('1.6, 3.6: Dead links and Check all links say what HOPS couldn\'t read, never "Config unavailable"', () => {
    for (const rel of ['api/dead_links.go', 'api/dead_links_scan.go']) {
      expect(go(rel), rel).not.toMatch(/Config unavailable|Failure history unavailable|the server is stopping|status checker isn't running/);
    }
  });
  it('5.1, 5.2: backups never say "ceiling" or "backup(s)" to the user', () => {
    // Every backup file of the store and the api, and Check database's words (owner, 2026-12-16: "Read the new backup
    // files"): no text in a string says "ceiling" as a word or "backup(s)"; kind names (ceiling-deleted) aren't text.
    const words = /"[^"\n]*(?:(?<![-\w])ceiling(?![-\w])|backup\(s\))[^"\n]*"/i;
    const backupFiles = [
      ...['store', 'api'].flatMap((dir) =>
        readdirSync(resolve(process.cwd(), '../backend/internal', dir))
          .filter((f) => f.includes('backup') && f.endsWith('.go') && !f.endsWith('_test.go'))
          .map((f) => `${dir}/${f}`),
      ),
      ...readdirSync(resolve(process.cwd(), '../backend/internal/dbcheck'))
        .filter((f) => f.endsWith('.go') && !f.endsWith('_test.go'))
        .map((f) => `dbcheck/${f}`),
    ];
    expect(backupFiles.length, 'backup files read').toBeGreaterThan(10);
    for (const rel of backupFiles) expect(go(rel), rel).not.toMatch(words);
    expect(go('api/backup_notices.go')).not.toMatch(/raise the ceiling/);
  });
});

describe('coverage (GUARDS G2)', () => {
  it('says how many files it scanned, and fails over none', () => guardCoverage('plainWordsGuard', shippedFiles(SRC), 300));
});
