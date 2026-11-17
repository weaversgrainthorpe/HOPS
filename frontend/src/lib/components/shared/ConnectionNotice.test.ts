import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import ConnectionNotice from './ConnectionNotice.svelte';

describe('ConnectionNotice (the one "can\'t reach HOPS" look, audit E3)', () => {
  it('a title, what it means, and the shared Retry', async () => {
    const onretry = vi.fn();
    render(ConnectionNotice, { title: "Can't reach the HOPS server", detail: 'Check that HOPS is running.', onretry });
    const alert = screen.getByRole('alert');
    expect(alert).toHaveTextContent("Can't reach the HOPS server");
    expect(alert).toHaveTextContent('Check that HOPS is running.');
    expect(alert.getAttribute('data-connection-notice')).toBe('warning');
    const retry = screen.getByRole('button', { name: 'Retry' });
    expect(retry.getAttribute('data-action')).toBe('retry');
    await fireEvent.click(retry);
    expect(onretry).toHaveBeenCalledOnce();
  });

  it('no Retry when there is nothing to retry', () => {
    render(ConnectionNotice, { title: 'This is a saved copy', role: 'status' });
    expect(screen.getByRole('status')).toBeTruthy();
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('an error tone for a server that answers with errors', () => {
    render(ConnectionNotice, { title: 'The HOPS server is answering with errors', tone: 'error', onretry: () => {} });
    expect(screen.getByRole('alert').getAttribute('data-connection-notice')).toBe('error');
  });
});
