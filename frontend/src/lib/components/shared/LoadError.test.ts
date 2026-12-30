import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import LoadError from './LoadError.svelte';
import { endSentence, errorReason, errorReasonInline, NO_REASON, withLead } from '#lib/utils/errors.ts';

describe('LoadError (the one "couldn\'t load" look, audit E1)', () => {
  it('says what failed and why, as an alert with Retry', async () => {
    const onretry = vi.fn();
    render(LoadError, { what: 'the icons', error: 'HOPS hit an error', onretry });
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent("Couldn't load the icons: HOPS hit an error.");
    expect(alert.classList.contains('alert-error')).toBe(true);
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(onretry).toHaveBeenCalledOnce();
  });

  it('says the list below is out of date when old data stays', () => {
    render(LoadError, { what: 'your backgrounds', error: 'down', stale: true, onretry: () => {} });
    expect(screen.getByRole('alert')).toHaveTextContent('The backgrounds below were loaded earlier and may be out of date.');
  });

  it('says nothing about old data when there is none', () => {
    render(LoadError, { what: 'the scans', error: 'down', onretry: () => {} });
    expect(screen.getByRole('alert').textContent).not.toMatch(/out of date/);
  });

  it('a message that already names what failed is not said twice', () => {
    render(LoadError, { what: 'the icons', error: "Couldn't load the icons", onretry: () => {} });
    expect(screen.getByRole('alert').textContent?.match(/Couldn't load the icons/g)).toHaveLength(1);
  });

  it('keeps Retry busy while the retry runs', async () => {
    let done!: () => void;
    const onretry = vi.fn(() => new Promise<void>((r) => (done = r)));
    render(LoadError, { what: 'the scans', error: 'down', onretry });
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(screen.getByRole('button', { name: 'Retrying…' })).toBeDisabled();
    done();
    await vi.waitFor(() => expect(screen.getByRole('button', { name: 'Retry' })).not.toBeDisabled());
  });

  it('an empty reason still says something', () => {
    render(LoadError, { what: 'the scans', error: '', onretry: () => {} });
    expect(screen.getByRole('alert')).toHaveTextContent("Couldn't load the scans: HOPS didn't say why. Try again; if it keeps happening, please report it in About HOPS (the ⓘ in the top bar, or in its ☰ menu) › Report issue, with what Settings › Logs shows (until HOPS next restarts).");
  });
});

describe('error text helpers', () => {
  it('endSentence adds a full stop only when needed', () => {
    expect(endSentence('down')).toBe('down.');
    expect(endSentence('down!')).toBe('down!');
  });
  it('errorReason uses the message, else the fallback', () => {
    expect(errorReason(new Error('boom'))).toBe('boom');
    expect(errorReason(new Error(''))).toBe(NO_REASON);
    expect(errorReasonInline(new Error(''))).toBe(NO_REASON.replace(/\.$/, ''));
    expect(errorReason(null, 'x')).toBe('x');
  });
  it('withLead never repeats the lead', () => {
    expect(withLead("Couldn't start the scan", 'busy')).toBe("Couldn't start the scan: busy");
    expect(withLead("Couldn't start the scan", "couldn't start the scan: busy")).toBe("couldn't start the scan: busy");
  });
});
