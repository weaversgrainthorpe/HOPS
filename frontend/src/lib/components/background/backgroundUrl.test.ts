import { describe, it, expect } from 'vitest';
import { cssUrl, isSafeBackgroundUrl } from './backgroundUrl';

describe('cssUrl', () => {
  it('escapes backslash and double quote', () => {
    expect(cssUrl('/backgrounds/a"b\\c.jpg')).toBe('url("/backgrounds/a\\"b\\\\c.jpg")');
  });
  it('percent-encodes control characters instead of dropping them', () => {
    expect(cssUrl('/backgrounds/a\nb\u0001c\u007f.jpg')).toBe('url("/backgrounds/a%0Ab%01c%7F.jpg")');
  });
  it('leaves brackets, quotes and spaces readable', () => {
    expect(cssUrl("/backgrounds/it's (1).jpg")).toBe('url("/backgrounds/it\'s (1).jpg")');
  });
});

describe('isSafeBackgroundUrl', () => {
  it.each(['/presets/x.jpg', '/pictures/' + 'ab'.repeat(32) + '.jpg'])('allows %j', (u) => {
    expect(isSafeBackgroundUrl(u)).toBe(true);
  });
  // A web address too: HOPS only ever sends /pictures/… and /presets/… (Task 9.39, A39-10).
  it.each(['https://a.example/x.jpg', 'http://a.example/x (1).jpg', '/api/config', '/', '/backgrounds/x.jpg', '/backgroundsx/a.jpg', '/backgrounds/../api/x', '/presets/%2e%2e/api', '/pictures/../hops.db', '//a.example/x.jpg', 'javascript:alert(1)', ' /backgrounds/a.jpg', 'data:image/png;base64,AA'])('refuses %j', (u) => {
    expect(isSafeBackgroundUrl(u)).toBe(false);
  });
});
