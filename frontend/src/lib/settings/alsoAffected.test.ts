import { describe, it, expect, vi, afterEach } from 'vitest';
import { get } from 'svelte/store';
import { confirmModalState, closeConfirmModal } from '$lib/stores/confirmModal';
import { alsoAffectedText, readAlsoAffected, confirmWithAlsoAffected, CHECKING_TEXT, UNKNOWN_TEXT, VIEWERS_TEXT } from './alsoAffected';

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
  it("a name HOPS couldn't read is said so, never an id shown as a name (review M1)", () => {
    const t = alsoAffectedText({ otherSignIns: [], editing: [{ dashboardId: 'd-123', dashboardName: '', here: true }] }, NOW);
    expect(t).toBe(`Also affected: a dashboard (HOPS couldn't read its name) is being edited in this browser; its unsaved changes will be lost. ${VIEWERS_TEXT}`);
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

// Review I1: the question opens at once; the line says it is checking, then the answer, or after the
// time limit that HOPS couldn't tell. The buttons are never blocked by it.
describe('confirmWithAlsoAffected', () => {
  afterEach(() => {
    vi.useRealTimers();
    if (get(confirmModalState).isOpen) closeConfirmModal(false);
  });
  const notes = () => get(confirmModalState).options?.notes;

  it('a server that never answers: opens at once, "Checking…", then "couldn\'t tell" after the limit; Confirm works throughout', async () => {
    vi.useFakeTimers();
    const answer = confirmWithAlsoAffected({ title: 'Restart HOPS?', message: 'm' }, { load: () => new Promise(() => {}), timeoutMs: 5000 });
    expect(get(confirmModalState).isOpen).toBe(true);
    expect(notes()).toEqual([CHECKING_TEXT]);
    await vi.advanceTimersByTimeAsync(5000);
    expect(notes()).toEqual([`Also affected: ${UNKNOWN_TEXT} ${VIEWERS_TEXT}`]);
    closeConfirmModal(true);
    expect(await answer).toBe(true);
  });

  it('confirmed before the answer: works, and the late answer touches no other question', async () => {
    let done: (v: { otherSignIns: { lastActive: string }[]; editing: [] }) => void = () => {};
    const answer = confirmWithAlsoAffected({ title: 'A', message: 'm' }, { load: () => new Promise((r) => (done = r)) });
    closeConfirmModal(true);
    expect(await answer).toBe(true);
    const next = confirmWithAlsoAffected({ title: 'B', message: 'm', notes: ['kept'] }, { load: () => new Promise(() => {}) });
    done({ otherSignIns: [], editing: [] });
    await new Promise((r) => setTimeout(r, 0));
    expect(notes()).toEqual(['kept', CHECKING_TEXT]);
    closeConfirmModal(false);
    expect(await next).toBe(false);
  });

  it('the answer fills the line in', async () => {
    const answer = confirmWithAlsoAffected({ title: 'R', message: 'm' }, { load: async () => ({ otherSignIns: [], editing: [] }) });
    await vi.waitFor(() => expect(notes()).toEqual(['Also affected: anyone viewing a dashboard will see it reload.']));
    closeConfirmModal(false);
    expect(await answer).toBe(false);
  });
});
