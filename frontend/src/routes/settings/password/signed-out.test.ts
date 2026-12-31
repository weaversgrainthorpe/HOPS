import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { get } from 'svelte/store';
import { createRawSnippet, mount, unmount } from 'svelte';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';

// Signed out in the middle of changing the password (Task 9.45): Settings takes the page away and asks for the password,
// so what became of the change is said beside it, as a toast: otherwise nobody knows which password to type. The real
// Settings shell around the real page; only HOPS's answers are made up.
vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
import { setPage } from '../../../test/mocks/app/page.svelte';
import { isAuthenticated, authChecked, mustChangePassword } from '#lib/stores/auth.ts';
import { toast } from '#lib/stores/toast.ts';
import Layout from '../+layout.svelte';
import PasswordPage from './+page.svelte';

const password = createRawSnippet(() => ({
  render: () => '<div></div>',
  setup: (el) => {
    const page = mount(PasswordPage, { target: el });
    return () => void unmount(page);
  }
}));

let answer: () => Response;
beforeEach(() => {
  setPage({ url: new URL('http://localhost/settings/password'), params: {}, route: { id: '/settings/password' } });
  vi.stubGlobal('fetch', vi.fn((url: string) => (String(url).endsWith('/auth/change-password') ? Promise.resolve(answer()) : new Promise(() => {}))));
  authChecked.set(true);
  mustChangePassword.set(false);
  isAuthenticated.set(true);
  toast.clear();
});
afterEach(() => vi.unstubAllGlobals());

async function change() {
  render(Layout, { props: { children: password } });
  await fireEvent.input(await screen.findByLabelText('Current password'), { target: { value: 'old password 1' } });
  await fireEvent.input(screen.getByLabelText('New password'), { target: { value: 'new password 22' } });
  await fireEvent.input(screen.getByLabelText('Confirm new password'), { target: { value: 'new password 22' } });
  await fireEvent.submit(document.querySelector('#change-password-form')!);
}
const toasts = () => get(toast).map((t) => t.message);

describe('Settings › Password, signed out while it is changed', () => {
  it("says beside the sign-in that the password wasn't changed", async () => {
    answer = () => new Response(JSON.stringify({ error: 'Unauthorized' }), { status: 401 });
    await change();
    await screen.findByRole('dialog', { name: 'Sign in' });
    expect(document.querySelector('#change-password-form')).toBeNull();
    await waitFor(() => expect(toasts()).toContain("The password wasn't changed: You were signed out."));
  });

  it('any other refusal stays on the form alone', async () => {
    answer = () => new Response(JSON.stringify({ error: 'The current password is wrong.' }), { status: 400 });
    await change();
    expect(await screen.findByText('The current password is wrong.')).toBeTruthy();
    expect(toasts()).toEqual([]);
  });
});
