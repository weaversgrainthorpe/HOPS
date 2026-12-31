import { describe, it, expect, vi, afterEach } from 'vitest';
import { get } from 'svelte/store';
import { confirmModalState, closeConfirmModal } from '#lib/stores/confirmModal.ts';
import { alsoAffectedText, readAlsoAffected, confirmWithAlsoAffected, CHECKING_TEXT, UNKNOWN_TEXT, VIEWERS_TEXT } from './alsoAffected';

const NOW = Date.parse('2026-11-18T10:00:00Z');
const minsAgo = (m: number) => new Date(NOW - m * 60_000).toISOString();

describe('alsoAffectedText', () => {
  it('nothing else signed in or editing: just the viewer sentence', () => {
    expect(alsoAffectedText({ otherSignIns: [], editing: [], runningScripts: [] }, NOW)).toBe('Also affected: anyone viewing a dashboard will see it reload.');
  });
  it('other browsers, the most recent first, and an edit in one of them (the owner\'s example)', () => {
    expect(
      alsoAffectedText({ otherSignIns: [{ lastActive: minsAgo(4) }, { lastActive: minsAgo(90) }], editing: [{ dashboardId: 'home', dashboardName: 'Home', here: false }], runningScripts: [] }, NOW)
    ).toBe(
      'Also affected: the admin is signed in on 2 other browsers (one active 4 minutes ago), and "Home" is being edited in one of them; its unsaved changes will be lost. ' +
        VIEWERS_TEXT
    );
  });
  it('one other browser, no edit', () => {
    expect(alsoAffectedText({ otherSignIns: [{ lastActive: minsAgo(0) }], editing: [], runningScripts: [] }, NOW)).toBe(
      `Also affected: the admin is signed in on 1 other browser (active just now). ${VIEWERS_TEXT}`
    );
  });
  it('an edit in this browser says so, never "you"', () => {
    const t = alsoAffectedText({ otherSignIns: [], editing: [{ dashboardId: 'w', dashboardName: 'Work', here: true }], runningScripts: [] }, NOW);
    expect(t).toBe(`Also affected: "Work" is being edited in this browser; its unsaved changes will be lost. ${VIEWERS_TEXT}`);
    expect(t).not.toMatch(/\byou\b/i);
  });
  it("a name HOPS couldn't read is said so, never an id shown as a name (review M1)", () => {
    const t = alsoAffectedText({ otherSignIns: [], editing: [{ dashboardId: 'd-123', dashboardName: '', here: true }], runningScripts: [] }, NOW);
    expect(t).toBe(`Also affected: a dashboard (HOPS couldn't read its name) is being edited in this browser; its unsaved changes will be lost. ${VIEWERS_TEXT}`);
  });
  it('several edits: their unsaved changes', () => {
    const t = alsoAffectedText(
      { otherSignIns: [{ lastActive: minsAgo(2) }], editing: [{ dashboardId: 'a', dashboardName: 'A', here: false }, { dashboardId: 'b', dashboardName: 'B', here: false }], runningScripts: [] },
      NOW
    );
    expect(t).toContain('"A" and "B" are being edited in that browser; their unsaved changes will be lost.');
  });
  // Task 6.2, R3-4: a restart, a restore or a factory reset loses sight of a running script, so the question says so.
  const backup = { action: 'backup', computerName: 'nas' };
  const update = { action: 'update', computerName: 'pgdev' };
  it('a running script: it goes on there, and HOPS won\'t show how it ends', () => {
    expect(alsoAffectedText({ otherSignIns: [], editing: [], runningScripts: [backup] }, NOW)).toBe(
      `Also affected: the script "backup" on "nas" is running: it goes on running there, and HOPS won't show how it ends. ${VIEWERS_TEXT}`
    );
  });
  it('several scripts, beside another browser and an edit', () => {
    expect(
      alsoAffectedText({ otherSignIns: [{ lastActive: minsAgo(4) }], editing: [{ dashboardId: 'h', dashboardName: 'Home', here: true }], runningScripts: [backup, update] }, NOW)
    ).toBe(
      'Also affected: the admin is signed in on 1 other browser (active 4 minutes ago), and "Home" is being edited in this browser; its unsaved changes will be lost. ' +
        `The scripts "backup" on "nas" and "update" on "pgdev" are running: they go on running there, and HOPS won't show how they end. ${VIEWERS_TEXT}`
    );
  });
  it('before a restore: a backup from before the computer was added stops its script', async () => {
    const load = (runningScripts: (typeof backup)[]) => async () => ({ otherSignIns: [], editing: [], runningScripts });
    expect(await readAlsoAffected(load([backup]), undefined, true)).toBe(
      'Also affected: the script "backup" on "nas" is running: it goes on running there, and HOPS won\'t show how it ends. ' +
        `If the backup is from before "nas" was added to HOPS, the script stops. ${VIEWERS_TEXT}`
    );
    expect(await readAlsoAffected(load([backup, update]), undefined, true)).toContain(
      "how they end. If the backup is from before one of those computers was added to HOPS, its scripts stop. "
    );
    expect(await readAlsoAffected(load([]), undefined, true)).toBe('Also affected: anyone viewing a dashboard will see it reload.');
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
    let done: (v: { otherSignIns: { lastActive: string }[]; editing: [], runningScripts: [] }) => void = () => {};
    const answer = confirmWithAlsoAffected({ title: 'A', message: 'm' }, { load: () => new Promise((r) => (done = r)) });
    closeConfirmModal(true);
    expect(await answer).toBe(true);
    const next = confirmWithAlsoAffected({ title: 'B', message: 'm', notes: ['kept'] }, { load: () => new Promise(() => {}) });
    done({ otherSignIns: [], editing: [], runningScripts: [] });
    await new Promise((r) => setTimeout(r, 0));
    expect(notes()).toEqual(['kept', CHECKING_TEXT]);
    closeConfirmModal(false);
    expect(await next).toBe(false);
  });

  it('the answer fills the line in', async () => {
    const answer = confirmWithAlsoAffected({ title: 'R', message: 'm' }, { load: async () => ({ otherSignIns: [], editing: [], runningScripts: [] }) });
    await vi.waitFor(() => expect(notes()).toEqual(['Also affected: anyone viewing a dashboard will see it reload.']));
    closeConfirmModal(false);
    expect(await answer).toBe(false);
  });

  // A37-5: Restart HOPS on a waiting restore applies it, so its question warns as the Restore question does.
  it('a question that applies a restore says a running script may stop; any other says it goes on', async () => {
    const load = async () => ({ otherSignIns: [], editing: [], runningScripts: [{ action: 'backup', computerName: 'nas' }] });
    const stops = 'If the backup is from before "nas" was added to HOPS, the script stops.';
    for (const restoring of [true, false]) {
      const answer = confirmWithAlsoAffected({ title: 'Restart HOPS?', message: 'm' }, { load, restoring });
      await vi.waitFor(() => expect(notes()![0]).toContain('"backup" on "nas" is running'));
      expect(notes()![0].includes(stops)).toBe(restoring);
      closeConfirmModal(false);
      await answer;
    }
  });
});
