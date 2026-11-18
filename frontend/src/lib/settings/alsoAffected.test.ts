import { describe, it, expect } from 'vitest';
import { alsoAffectedText, readAlsoAffected, UNKNOWN_TEXT, VIEWERS_TEXT } from './alsoAffected';

const NOW = Date.parse('2026-11-18T10:00:00Z');
const minsAgo = (m: number) => new Date(NOW - m * 60_000).toISOString();

describe('alsoAffectedText', () => {
  it('nothing else signed in or editing: just the viewer sentence', () => {
    expect(alsoAffectedText({ otherSignIns: [], editing: [] }, NOW)).toBe('Also affected: anyone viewing a dashboard will see it reload.');
  });
  it('other browsers, the most recent first, and an edit in one of them (the owner\'s example)', () => {
    expect(
      alsoAffectedText({ otherSignIns: [{ lastActive: minsAgo(4) }, { lastActive: minsAgo(90) }], editing: [{ dashboardId: 'home', dashboardName: 'Home', here: false }] }, NOW)
    ).toBe(
      'Also affected: the admin is signed in on 2 other browsers (one active 4 minutes ago), and "Home" is being edited in one of them; its unsaved changes will be lost. ' +
        VIEWERS_TEXT
    );
  });
  it('one other browser, no edit', () => {
    expect(alsoAffectedText({ otherSignIns: [{ lastActive: minsAgo(0) }], editing: [] }, NOW)).toBe(
      `Also affected: the admin is signed in on 1 other browser (active just now). ${VIEWERS_TEXT}`
    );
  });
  it('an edit in this browser says so, never "you"', () => {
    const t = alsoAffectedText({ otherSignIns: [], editing: [{ dashboardId: 'w', dashboardName: 'Work', here: true }] }, NOW);
    expect(t).toBe(`Also affected: "Work" is being edited in this browser; its unsaved changes will be lost. ${VIEWERS_TEXT}`);
    expect(t).not.toMatch(/\byou\b/i);
  });
  it('several edits: their unsaved changes', () => {
    const t = alsoAffectedText(
      { otherSignIns: [{ lastActive: minsAgo(2) }], editing: [{ dashboardId: 'a', dashboardName: 'A', here: false }, { dashboardId: 'b', dashboardName: 'B', here: false }] },
      NOW
    );
    expect(t).toContain('"A" and "B" are being edited in that browser; their unsaved changes will be lost.');
  });
  it("couldn't be read: says so plainly, and still the viewer sentence", async () => {
    expect(alsoAffectedText(null)).toBe(`Also affected: ${UNKNOWN_TEXT} ${VIEWERS_TEXT}`);
    expect(await readAlsoAffected(() => Promise.reject(new Error('HTTP 500')))).toBe(`Also affected: ${UNKNOWN_TEXT} ${VIEWERS_TEXT}`);
  });
});
