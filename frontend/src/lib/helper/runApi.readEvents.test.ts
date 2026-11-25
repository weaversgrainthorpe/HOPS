// A run stream's reader that can't be cancelled is a broken stream: the failure goes to the caller's
// failure path (shown on screen as "The output stream dropped (…)"), never dropped (R2).
import { describe, it, expect } from 'vitest';
import { readEvents } from './runApi';

function fakeResponse(read: () => Promise<{ done: boolean; value?: Uint8Array }>, cancel: () => Promise<void>): Response {
  return { body: { getReader: () => ({ read, cancel }) } } as unknown as Response;
}

describe('readEvents ending', () => {
  it('a clean end whose cancel fails rejects with that failure', async () => {
    const res = fakeResponse(async () => ({ done: true }), async () => { throw new Error('stream broke'); });
    await expect(readEvents(res, () => false, 60_000, () => {})).rejects.toThrow('stream broke');
  });
  it('a run that is over stays over when its cancel fails, and the failure is reported on its own', async () => {
    const res = fakeResponse(async () => ({ done: false, value: new TextEncoder().encode('id: 1\nevent: out\ndata: {}\n\n') }), async () => { throw new Error('stream broke'); });
    const failures: unknown[] = [];
    await expect(readEvents(res, () => true, 60_000, () => {}, (e) => failures.push(e))).resolves.toBe(true);
    expect(failures).toHaveLength(1);
  });
  it('a clean end whose cancel works resolves', async () => {
    const res = fakeResponse(async () => ({ done: true }), async () => {});
    await expect(readEvents(res, () => false, 60_000, () => {})).resolves.toBe(false);
  });
  it('a read that fails throws the read failure, even when the cancel fails too', async () => {
    const res = fakeResponse(async () => { throw new Error('read failed'); }, async () => { throw new Error('cancel failed'); });
    await expect(readEvents(res, () => false, 60_000, () => {})).rejects.toThrow('read failed');
  });
});
