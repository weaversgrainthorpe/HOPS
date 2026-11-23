import { describe, it, expect, vi, beforeEach } from 'vitest';
import { render, screen, fireEvent, waitFor, cleanup } from '@testing-library/svelte';

// Task 138: Settings › Discovery › Your domain. A fake server keeps the saved value, so a reload reads it back;
// the server's refusal is shown on the row.
const server = vi.hoisted(() => ({ value: '', refuse: '' }));

vi.mock('$app/navigation', () => ({ goto: vi.fn(async () => {}), beforeNavigate: vi.fn(), afterNavigate: vi.fn() }));
vi.mock('$lib/utils/api', async () => ({
  ...(await vi.importActual<object>('$lib/utils/api')),
  listSettings: vi.fn(async () => ({
    settings: [
      {
        key: 'discovery.domain',
        type: 'domain',
        value: server.value,
        default: '',
        restartRequired: false,
        description:
          "If your sites are also reachable by name through your own domain (for example via a reverse proxy), type the domain here. A scan then tries https://<machine name>.<your domain>/ for each machine it can name, and uses that link when it's the same app."
      }
    ]
  }))
}));
vi.mock('$lib/stores/config', async () => ({
  ...(await vi.importActual<object>('$lib/stores/config')),
  saveGlobalSetting: vi.fn(async (_key: string, value: string) => {
    if (server.refuse) throw new Error(server.refuse);
    server.value = value;
  })
}));

import DomainSetting from './DomainSetting.svelte';
import { saveGlobalSetting } from '$lib/stores/config';

const box = () => screen.getByLabelText('Your domain') as HTMLInputElement;
const saveButton = () => screen.getByRole('button', { name: /^Save/ }) as HTMLButtonElement;

beforeEach(() => {
  server.value = '';
  server.refuse = '';
  vi.mocked(saveGlobalSetting).mockClear();
});

describe('Your domain (Settings › Discovery)', () => {
  it('shows the explanation and the example, empty (off) by default', async () => {
    render(DomainSetting);
    await waitFor(() => expect(box()).toBeTruthy());
    expect(box().value).toBe('');
    expect(box().placeholder).toBe('e.g. example.com');
    expect(screen.getByText(/A scan then tries https:\/\/<machine name>\.<your domain>\//)).toBeTruthy();
    expect(screen.getByText(/leave it empty to turn this off/)).toBeTruthy();
    expect(saveButton().disabled).toBe(true);
  });

  it('saves what is typed as the server keeps it, and a reload shows it', async () => {
    render(DomainSetting);
    await waitFor(() => expect(box()).toBeTruthy());
    await fireEvent.input(box(), { target: { value: '  Example.COM ' } });
    expect(saveButton().disabled).toBe(false);
    await fireEvent.click(saveButton());
    await waitFor(() => expect(saveGlobalSetting).toHaveBeenCalledWith('discovery.domain', 'example.com'));
    await waitFor(() => expect(box().value).toBe('example.com'));
    cleanup();
    render(DomainSetting); // the page opened again
    await waitFor(() => expect(box().value).toBe('example.com'));
    expect(saveButton().disabled).toBe(true);
  });

  it("a bad value is refused on the row, in the server's words, and the edit is kept", async () => {
    server.refuse = 'Type only the domain, without https:// in front: for example example.com.';
    render(DomainSetting);
    await waitFor(() => expect(box()).toBeTruthy());
    await fireEvent.input(box(), { target: { value: 'https://example.com' } });
    await fireEvent.click(saveButton());
    await waitFor(() => expect(screen.getByRole('alert').textContent).toContain('without https:// in front'));
    expect(box().value).toBe('https://example.com');
    expect(server.value).toBe('');
  });
});
