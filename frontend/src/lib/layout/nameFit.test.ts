import { describe, it, expect } from 'vitest';
import { camelParts, longestWordEm, widestSegmentEm } from './nameFit';

describe('longestWordEm: how wide the longest word of a name is, in em', () => {
  it('measures the longest word (an estimate without a canvas)', () => {
    const one = longestWordEm('HomeAssistant');
    expect(one).toBeGreaterThan(5);
    expect(longestWordEm('Home Assistant')).toBeLessThan(one);
    expect(longestWordEm('Home Assistant')).toBeCloseTo(longestWordEm('Assistant'), 5);
  });
  it('an empty name is a sensible 1em', () => {
    expect(longestWordEm('')).toBe(1);
    expect(longestWordEm('   ')).toBe(1);
  });
});

describe('camel-case names break at their case boundary, not mid-word', () => {
  it('splits a word where a capital follows a lower-case letter', () => {
    expect(camelParts('HomeAssistant')).toEqual(['Home', 'Assistant']);
    expect(camelParts('nodeRedServer')).toEqual(['node', 'Red', 'Server']);
    expect(camelParts('WARP')).toEqual(['WARP']);
    expect(camelParts('HALo')).toEqual(['HALo']);
    expect(camelParts('HAV5')).toEqual(['HAV5']);
    expect(camelParts('')).toEqual(['']);
  });
  // Task 8.80: written on the old line (a look back for a lower-case letter, which Safari before 16.4 can't read).
  it.each([
    ['', ['']],
    ['home', ['home']],
    ['Home', ['Home']],
    ['aB', ['a', 'B']],
    ['aBcD', ['a', 'Bc', 'D']],
    ['homeAssistantOS', ['home', 'Assistant', 'OS']], // a run of capitals stays whole
    ['OSHome', ['OSHome']],
    ['homeA', ['home', 'A']],
    ['web2Go', ['web2Go']], // a digit is no lower-case letter
    ['Port8080', ['Port8080']],
    ['h2oTest', ['h2o', 'Test']],
    ['ÉcoleNormale', ['École', 'Normale']], // only a to z and A to Z count
    ['caféBar', ['caféBar']],
    ['uneÉcole', ['uneÉcole']],
    ['nas😀Box', ['nas😀Box']],
    ['pi-holeAdmin', ['pi-hole', 'Admin']],
    ['myTV\u0000myBox', ['my', 'TV\u0000my', 'Box']],
    [null, ['']],
    [undefined, ['']]
  ])('the parts of %j', (word, parts) => {
    expect(camelParts(word as string)).toEqual(parts);
    expect(camelParts(word as string).join('')).toBe(word ?? ''); // no letter is lost
  });
  it('an empty or missing name, and a name of several words', () => {
    for (const none of ['', '  ', null, undefined]) {
      expect(widestSegmentEm(none as string)).toBe(1);
      expect(longestWordEm(none as string)).toBe(1);
    }
    expect(widestSegmentEm('myHomeAssistant caféBar')).toBeCloseTo(longestWordEm('Assistant'), 5);
    expect(longestWordEm('myHomeAssistant caféBar')).toBeCloseTo(longestWordEm('myHomeAssistant'), 5);
  });
  it('the widest camel segment is narrower than the whole word', () => {
    expect(widestSegmentEm('HomeAssistant')).toBeLessThan(longestWordEm('HomeAssistant'));
    expect(widestSegmentEm('HomeAssistant')).toBeCloseTo(longestWordEm('Assistant'), 5);
    expect(widestSegmentEm('WARP')).toBeCloseTo(longestWordEm('WARP'), 5);
  });
  it('the widest word is the widest by width, not by letter count (estimate: equal widths per letter)', () => {
    expect(longestWordEm('ab abcdef')).toBeCloseTo(longestWordEm('abcdef'), 5);
  });
});
