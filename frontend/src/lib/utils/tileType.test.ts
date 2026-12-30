import { describe, it, expect } from 'vitest';
import { fieldsForType, sshScriptProblems, startsSignedInOnly } from './tileType';
import type { TileItem } from '#lib/types/index.ts';

const ssh: TileItem = {
  id: 't', kind: 'script', name: 'Backup', size: 'medium',
  script: { computer: 'h-pgdev', action: 'backup', showOutput: false, whenClicked: 'confirm', stopAfterMinutes: 30, signedInOnly: true },
  description: 'nightly', color: '#112233', icon: 'none'
};
const link: TileItem = {
  id: 't', kind: 'link', name: 'Plex', link: { url: 'https://plex.example.com', awayUrl: 'https://plex.example.net', openMode: 'iframe', statusCheck: true },
  icon: 'mdi:plex', size: 'large',
  description: 'Films', color: '#aa3300'
};

describe('fieldsForType', () => {
  it.each(['link', 'note'] as const)('script to %s removes the script part only', (kind) => {
    const out = fieldsForType(ssh, kind);
    expect(out).not.toHaveProperty('script');
    expect(out.kind).toBe(kind);
    expect(out).toMatchObject({ id: 't', name: 'Backup', description: 'nightly', color: '#112233', icon: 'none' });
  });

  it('link to script removes the link part only', () => {
    const out = fieldsForType(link, 'script');
    expect(out).not.toHaveProperty('link');
    expect(out.kind).toBe('script');
    expect(out).toMatchObject({ id: 't', name: 'Plex', icon: 'mdi:plex', size: 'large', description: 'Films', color: '#aa3300' });
  });

  const note: TileItem = {
    id: 't', kind: 'note', name: 'Memo', icon: '', size: 'medium',
    note: { shape: 'sticky', noteDroop: false }, description: 'remember', color: '#334455'
  };

  it('note to link removes the note part only', () => {
    const out = fieldsForType({ ...note, link: { url: 'https://a.example.com', statusCheck: false } }, 'link');
    expect(out).not.toHaveProperty('note');
    expect(out.link).toEqual({ url: 'https://a.example.com', statusCheck: false });
    expect(out.kind).toBe('link');
    expect(out).toMatchObject({ id: 't', name: 'Memo', description: 'remember', color: '#334455' });
  });

  it('link to note removes the link part only', () => {
    const out = fieldsForType({ ...link, note: { shape: 'taped', noteDroop: false } }, 'note');
    expect(out).not.toHaveProperty('link');
    expect(out.note).toEqual({ shape: 'taped', noteDroop: false });
    expect(out.kind).toBe('note');
    expect(out).toMatchObject({ id: 't', name: 'Plex', description: 'Films', color: '#aa3300' });
  });

  it('does not change its input', () => {
    const before = JSON.stringify(ssh);
    fieldsForType(ssh, 'link');
    expect(JSON.stringify(ssh)).toBe(before);
  });

  it('keeps the SSH fields when staying script, and the link fields when staying link', () => {
    expect(fieldsForType(ssh, 'script')).toMatchObject({ script: { computer: 'h-pgdev', action: 'backup', stopAfterMinutes: 30, signedInOnly: true } });
    expect(fieldsForType(link, 'link')).toMatchObject({ link: { url: 'https://plex.example.com', openMode: 'iframe' } });
  });
});

describe('sshScriptProblems: the same rules as the server (verify.go checkSshScripts)', () => {
  it('a good action and limit: no problems', () => {
    expect(sshScriptProblems({ computer: 'h1', action: 'restart-plex', stopAfterMinutes: undefined })).toEqual({});
    expect(sshScriptProblems({ computer: 'h1', action: 'x'.repeat(200), stopAfterMinutes: 10080 })).toEqual({});
    expect(sshScriptProblems({ computer: 'h1', action: 'example-say-hello', stopAfterMinutes: 1 })).toEqual({});
  });

  it('action: required, 1 to 200 characters, no slash or backslash', () => {
    expect(sshScriptProblems({ computer: 'h1', action: '' }).action).toBe('Choose the script to run.');
    expect(sshScriptProblems({ computer: 'h1', action: '   ' }).action).toBe('Choose the script to run.');
    expect(sshScriptProblems({ computer: 'h1', action: '', typed: true }).action).toBe('Type the name of the script to run.');
    expect(sshScriptProblems({ computer: 'h1', action: 'x'.repeat(201) }).action).toBe('The script name is 201 characters: it must be 1 to 200.');
    expect(sshScriptProblems({ computer: 'h1', action: 'x'.repeat(1200) }).action).toBe('The script name is 1,200 characters: it must be 1 to 200.'); // Task 9.31 (A31-7)
    expect(sshScriptProblems({ computer: 'h1', action: 'a/b' }).action).toBe("A script name can't contain a slash or backslash: it's a name in the HOPS actions folder, not a path.");
    expect(sshScriptProblems({ computer: 'h1', action: 'a\\b' }).action).toBe("A script name can't contain a slash or backslash: it's a name in the HOPS actions folder, not a path.");
  });

  it('Stop it after: a whole number of minutes from 1 to 10080 (a week)', () => {
    const msg = 'The time limit must be a whole number from 1 to 10,080 minutes (7 days).';
    for (const m of [0, -1, 1.5, 10081, Number.NaN]) expect(sshScriptProblems({ computer: 'h1', action: 'a', stopAfterMinutes: m }).stopAfter).toBe(msg);
  });

  it('computer: required (a computer from Settings › HOPS helpers), at most 64 characters', () => {
    const msg = 'Choose the computer this script runs on.';
    expect(sshScriptProblems({ computer: '', action: 'a' }).computer).toBe(msg);
    expect(sshScriptProblems({ computer: '  ', action: 'a' }).computer).toBe(msg);
    expect(sshScriptProblems({ computer: 'h'.repeat(65), action: 'a' }).computer).toBe(msg);
    expect(sshScriptProblems({ computer: 'h'.repeat(64), action: 'a' })).toEqual({});
  });

  it('counts characters as the server does (code points, not UTF-16 units)', () => {
    expect(sshScriptProblems({ computer: 'h1', action: '😀'.repeat(200) })).toEqual({});
  });
});

describe('startsSignedInOnly (safe by default)', () => {
  it('a new tile, or a link or note becoming a remote script tile, starts on Only people signed in to HOPS', () => {
    expect(startsSignedInOnly({})).toBe(true);
    expect(startsSignedInOnly(link)).toBe(true);
    expect(startsSignedInOnly({ kind: 'note' })).toBe(true);
  });
  it('an existing remote script tile (or its duplicate, copy or HOPS import) keeps its own setting; absent is signed-in only', () => {
    expect(startsSignedInOnly(ssh)).toBe(true);
    expect(startsSignedInOnly({ ...ssh, script: undefined })).toBe(true);
    expect(startsSignedInOnly({ ...ssh, script: { ...ssh.script!, signedInOnly: false } })).toBe(false);
  });
});
