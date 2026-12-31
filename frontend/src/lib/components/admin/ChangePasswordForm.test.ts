import { describe, it, expect, vi, afterEach } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import ChangePasswordForm from './ChangePasswordForm.svelte';
import { ANSWER_UNREADABLE } from '#lib/utils/errors.ts';

afterEach(() => vi.unstubAllGlobals());

// Task 9.30, A30-3: a reverse proxy whose own sign-in ended answers the change with its sign-in page (200). HOPS never
// saw the change, so the old password still works: it was said as saved.
describe('Change password', () => {
  it("an answer that isn't HOPS's is a failure on the form, never saved", async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response('<html>Sign in to the proxy</html>', { status: 200 })));
    const { container } = render(ChangePasswordForm);
    const [current, next, again] = container.querySelectorAll<HTMLInputElement>('input');
    await fireEvent.input(current, { target: { value: 'old password 1' } });
    await fireEvent.input(next, { target: { value: 'new password 22' } });
    await fireEvent.input(again, { target: { value: 'new password 22' } });
    await fireEvent.submit(container.querySelector('form')!);
    expect(await screen.findByText(ANSWER_UNREADABLE)).toBeTruthy();
    expect(screen.queryByText(/Saved "Password"/)).toBeNull();
  });
});
