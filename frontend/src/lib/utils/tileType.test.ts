import { describe, it, expect } from 'vitest';
import { fieldsForType } from './tileType';
import type { Entry } from '$lib/types';

const ssh: Entry = {
  id: 't', type: 'sshScript', name: 'Backup', url: '', icon: '', openMode: 'newtab', size: 'medium', order: 0,
  action: 'backup', showOutput: false, whenClicked: 'confirm', stopAfterMinutes: 30,
  description: 'nightly', color: '#112233', noIcon: true
};
const link: Entry = {
  id: 't', type: 'link', name: 'Plex', url: 'https://plex.example.com', awayUrl: 'https://plex.example.net',
  icon: 'mdi:plex', openMode: 'iframe', size: 'large', order: 0, statusCheck: { type: 'http', enabled: true, interval: 60 },
  description: 'Films', color: '#aa3300'
};

describe('fieldsForType', () => {
  it.each(['link', 'note', undefined] as const)('sshScript to %s removes the four SSH script fields only', (type) => {
    const out = fieldsForType(ssh, type);
    for (const k of ['action', 'showOutput', 'whenClicked', 'stopAfterMinutes']) expect(out).not.toHaveProperty(k);
    expect(out.type).toBe(type);
    expect(out).toMatchObject({ id: 't', name: 'Backup', description: 'nightly', color: '#112233', noIcon: true, openMode: 'newtab' });
  });

  it('link to sshScript removes url, awayUrl, openMode and statusCheck only', () => {
    const out = fieldsForType(link, 'sshScript');
    for (const k of ['url', 'awayUrl', 'openMode', 'statusCheck']) expect(out).not.toHaveProperty(k);
    expect(out.type).toBe('sshScript');
    expect(out).toMatchObject({ id: 't', name: 'Plex', icon: 'mdi:plex', size: 'large', description: 'Films', color: '#aa3300' });
  });

  it('does not change its input', () => {
    const before = JSON.stringify(ssh);
    fieldsForType(ssh, 'link');
    expect(JSON.stringify(ssh)).toBe(before);
  });

  it('keeps the SSH fields when staying sshScript, and the link fields when staying link', () => {
    expect(fieldsForType(ssh, 'sshScript')).toMatchObject({ action: 'backup', stopAfterMinutes: 30 });
    expect(fieldsForType(link, 'link')).toMatchObject({ url: 'https://plex.example.com', openMode: 'iframe' });
  });
});
