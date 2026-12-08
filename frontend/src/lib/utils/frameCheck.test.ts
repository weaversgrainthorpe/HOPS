import { describe, it, expect } from 'vitest';
import { frameAskFailed, frameLine, frameNotice, insideRefusedText, insideSummaryText, insideUnknownText } from './frameCheck';

// R3.6-IH: three answers, never collapsed, each saying what to do.
describe('Inside HOPS check wording', () => {
  it('the dialog line says each answer, and what to choose when it matters', () => {
    expect(frameLine({ state: 'opens' })).toEqual({ text: 'As far as HOPS can tell, this site opens inside HOPS.', warn: false });
    expect(frameLine({ state: 'refuses' })).toEqual({
      text: "This site doesn't let other pages show it, so Inside HOPS shows a blank window. To open it, choose In a new tab or In this tab.",
      warn: true
    });
    expect(frameLine({ state: 'unknown', reason: 'HOPS couldn\'t reach it: no answer in 10 s' }).text).toBe(
      "Couldn't check whether this site opens inside HOPS: HOPS couldn't reach it: no answer in 10 s. If its window stays blank, choose In a new tab or In this tab."
    );
    expect(frameAskFailed('SESSION_EXPIRED').text).toContain('you are signed out. Sign in again to check it.');
  });

  it('after Save, only an answer that needs attention becomes a notice', () => {
    expect(frameNotice('NAS', { state: 'opens' })).toBe('');
    expect(frameNotice('NAS', { state: 'refuses' })).toBe(
      '"NAS" won\'t open inside HOPS: its site doesn\'t let other pages show it, so its window stays blank. To fix it, edit the tile and set "When clicked, open" to In a new tab or In this tab.'
    );
    expect(frameNotice('', { state: 'unknown', reason: "the site's answer couldn't be read" })).toContain('"Untitled"');
  });

  it("Check all links now's groups and summary", () => {
    expect(insideRefusedText(1)).toContain('This tile is set to open Inside HOPS');
    expect(insideRefusedText(2)).toContain('These tiles are set to open Inside HOPS');
    expect(insideUnknownText(2)).toContain("HOPS couldn't tell whether these tiles open inside HOPS");
    const none = { checked: 0, refused: [], unknown: [], unanswered: 0 };
    expect(insideSummaryText(none)).toBe('');
    expect(insideSummaryText({ ...none, checked: 3 })).toBe('As far as HOPS can tell, all 3 tiles set to open Inside HOPS open there.');
    expect(insideSummaryText({ ...none, unanswered: 1 })).toBe(
      "1 tile set to open Inside HOPS didn't answer (listed above), so HOPS couldn't check whether it opens there."
    );
  });
});
