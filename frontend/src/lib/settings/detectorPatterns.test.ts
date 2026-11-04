import { describe, it, expect } from 'vitest';
import { checkPattern, checkHeaderPattern, checkCertName } from './detectorPatterns';

describe('checkPattern', () => {
  it('refuses a pattern that matches the empty string', () => {
    expect(checkPattern('.*')).toContain('matches the empty string');
  });
  it('leaves syntax JavaScript cannot compile to the server', () => {
    expect(checkPattern('(?s)foo.*bar')).toBeNull();
    expect(checkPattern('(?P<n>abcd)')).toBeNull();
    expect(checkPattern('(abcd')).toBeNull();
  });
  it('still applies the length rules to uncompilable patterns', () => {
    expect(checkPattern('(?s')).toContain('too short');
    expect(checkPattern('(?P<n>' + 'a'.repeat(200))).toContain('too long');
  });
  it('refuses fewer than 4 characters', () => {
    expect(checkPattern('abc')).toContain('too short');
  });
  it('refuses more than 200 characters', () => {
    expect(checkPattern('a'.repeat(201))).toContain('too long');
  });
  it('accepts a good pattern', () => {
    expect(checkPattern('pi-?hole')).toBeNull();
  });
});

describe('checkHeaderPattern', () => {
  it('refuses a bare key and explains the format', () => {
    expect(checkHeaderPattern('server')).toContain('key: pattern');
  });
  it('refuses an empty expression', () => {
    expect(checkHeaderPattern('server:  ')).toContain('key: pattern');
  });
  it('checks the expression part', () => {
    expect(checkHeaderPattern('server: .*')).toContain('matches the empty string');
    expect(checkHeaderPattern('server: (?s)abcd')).toBeNull();
  });
  it('accepts name: regexp', () => {
    expect(checkHeaderPattern('server: ^FTL')).toBeNull();
  });
});

describe('checkCertName', () => {
  it('refuses short names', () => {
    expect(checkCertName('ab')).toContain('too short');
  });
  it('accepts a name', () => {
    expect(checkCertName('pve-ssl')).toBeNull();
  });
});
