import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import RestartPanel from './RestartPanel.svelte';

const line = (text: string) => createRawSnippet(() => ({ render: () => `<p>${text}</p>` }));

// THE Restart HOPS panel (consistency R1): Global settings and a waiting restore on Backups.
describe('RestartPanel', () => {
  it('waiting: the warning card (the theme banner look), a warning Restart HOPS button, the page\'s extra action', async () => {
    const onrestart = vi.fn();
    render(RestartPanel, {
      waiting: true,
      onrestart,
      status: line('A restore is waiting.'),
      actions: createRawSnippet(() => ({ render: () => '<button type="button">Cancel the restore</button>' }))
    });
    const panel = screen.getByTestId('restart-panel');
    expect(panel.classList.contains('status-banner')).toBe(true);
    expect(panel.classList.contains('boxed')).toBe(true);
    expect(panel.classList.contains('tone-info')).toBe(false);
    expect(panel.getAttribute('aria-labelledby')).toBeTruthy();
    expect(screen.getByText('Restart HOPS', { selector: 'strong' })).toBeTruthy();
    expect(screen.getByText('A restore is waiting.')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Cancel the restore' })).toBeTruthy();
    expect(screen.getByTestId('other-restart-ways')).toBeTruthy();
    await fireEvent.click(screen.getByRole('button', { name: 'Restart HOPS' }));
    expect(onrestart).toHaveBeenCalledTimes(1);
  });

  it('nothing waits: the information card; busy only on the button; a failure is the shared .alert-error', () => {
    render(RestartPanel, { waiting: false, busy: true, onrestart: () => {}, status: line('Nothing waits.'), error: "HOPS didn't restart: refused. Nothing changed." });
    expect(screen.getByTestId('restart-panel').classList.contains('tone-info')).toBe(true);
    const btn = screen.getByRole('button', { name: /Restart HOPS/ }) as HTMLButtonElement;
    expect(btn.disabled).toBe(true);
    expect(screen.queryByText(/waiting for it to answer/)).toBeNull();
    const err = screen.getByTestId('restart-status');
    expect(err.classList.contains('alert-error')).toBe(true);
    expect(err.getAttribute('role')).toBe('alert');
  });
});
