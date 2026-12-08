import { describe, it, expect } from 'vitest';
import {
  frameAskFailed, frameAskFailedNotice, frameLine, frameNotice, insideRefusedText, insideSummaryText, insideUnknownRow, insideUnknownText
} from './frameCheck';

// R3.6-IH: three answers, never collapsed, each saying what to do; one sentence joined with "because", never chained
// colons (review IH-5).
describe('Inside HOPS check wording', () => {
  it('the dialog line says each answer, and what to choose when it matters', () => {
    expect(frameLine({ state: 'opens' })).toEqual({ text: 'As far as HOPS can tell, this site opens inside HOPS.', warn: false });
    expect(frameLine({ state: 'refuses' })).toEqual({
      text: "This site doesn't let other pages show it, so Inside HOPS shows a blank window. To open it, choose In a new tab or In this tab.",
      warn: true
    });
    expect(frameLine({ state: 'unknown', reason: "HOPS couldn't reach it (no answer in 10 s)" })).toEqual({
      text: "Couldn't check whether this site opens inside HOPS, because HOPS couldn't reach it (no answer in 10 s). If its window stays blank, choose In a new tab or In this tab.",
      warn: true
    });
    expect(frameLine({ state: 'unknown', reason: 'HOPS never contacts this kind of address, for safety' }).text).toBe(
      "Couldn't check whether this site opens inside HOPS, because HOPS never contacts this kind of address, for safety. If its window stays blank, choose In a new tab or In this tab."
    );
    // HOPS couldn't tell its own address: the server adds the step that fits the place (review R2-3).
    expect(frameLine({ state: 'unknown', reason: "HOPS couldn't tell its own address. Reload the page and choose Inside HOPS again" }).text).toBe(
      "Couldn't check whether this site opens inside HOPS, because HOPS couldn't tell its own address. Reload the page and choose Inside HOPS again. If its window stays blank, choose In a new tab or In this tab."
    );
  });

  it("HOPS couldn't be asked: its own sentence, then what to do", () => {
    expect(frameAskFailed('This preview is look-only: nothing was changed.').text).toBe(
      "Couldn't check whether this site opens inside HOPS. This preview is look-only: nothing was changed. If its window stays blank, choose In a new tab or In this tab."
    );
    expect(frameAskFailed('SESSION_EXPIRED').text).toBe(
      "Couldn't check whether this site opens inside HOPS. You are signed out: sign in again to check it. If its window stays blank, choose In a new tab or In this tab."
    );
    expect(frameAskFailedNotice('NAS', 'HOPS could not be reached')).toBe(
      'Couldn\'t check whether "NAS" opens inside HOPS. HOPS could not be reached. If its window stays blank, edit the tile and set "When clicked, open" to In a new tab or In this tab.'
    );
  });

  it('after Save, only an answer that needs attention becomes a notice', () => {
    expect(frameNotice('NAS', { state: 'opens' })).toBe('');
    expect(frameNotice('NAS', { state: 'refuses' })).toBe(
      '"NAS" won\'t open inside HOPS: its site doesn\'t let other pages show it, so its window stays blank. To fix it, edit the tile and set "When clicked, open" to In a new tab or In this tab.'
    );
    expect(frameNotice('', { state: 'unknown', reason: "the site's answer couldn't be read" })).toBe(
      'Couldn\'t check whether "Untitled" opens inside HOPS, because the site\'s answer couldn\'t be read. If its window stays blank, edit the tile and set "When clicked, open" to In a new tab or In this tab.'
    );
  });

  it("Check all links now's groups, rows and summary", () => {
    expect(insideRefusedText(1)).toContain('This tile is set to open Inside HOPS');
    expect(insideRefusedText(2)).toContain('These tiles are set to open Inside HOPS');
    expect(insideUnknownText(2)).toContain("HOPS couldn't tell whether these tiles open inside HOPS");
    expect(insideUnknownRow("the site's answer couldn't be read")).toBe("Couldn't check, because the site's answer couldn't be read.");
    expect(insideUnknownRow("HOPS couldn't tell its own address. Reload the page and click Check all links now again")).toBe(
      "Couldn't check, because HOPS couldn't tell its own address. Reload the page and click Check all links now again."
    );
    const none = { checked: 0, refused: [], unknown: [], unanswered: 0 };
    expect(insideSummaryText(none, true)).toBe('');
    expect(insideSummaryText({ ...none, checked: 3 }, true)).toBe('As far as HOPS can tell, all 3 tiles set to open Inside HOPS open there.');
    // A check that hasn't finished is never an all-clear (review IH-6).
    expect(insideSummaryText({ ...none, checked: 2 }, false)).toBe('');
    expect(insideSummaryText({ ...none, unanswered: 1 }, true)).toBe(
      "1 tile set to open Inside HOPS didn't answer (listed above), so HOPS couldn't check whether it opens there."
    );
  });
});
