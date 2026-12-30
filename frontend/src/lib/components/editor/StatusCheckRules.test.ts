import { describe, it, expect } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import StatusCheckRules from './StatusCheckRules.svelte';

type Props = { ssh?: boolean; timeoutSeconds?: string; upMode?: 'normal' | 'custom'; upCodes?: string; mustContain?: string; valid?: boolean };
function mount(p: Props = {}) {
  return render(StatusCheckRules, { ssh: false, timeoutSeconds: '', upMode: 'normal', upCodes: '', mustContain: '', valid: true, ...p });
}
const timeout = () => screen.getByLabelText('Wait for an answer for') as HTMLInputElement;
const must = () => screen.getByLabelText('Page must contain') as HTMLInputElement;
const codes = () => screen.queryByPlaceholderText('e.g. 200-299, 404') as HTMLInputElement | null;

describe('StatusCheckRules', () => {
  it('renders three controls for a web tile with the hints', () => {
    mount();
    expect(timeout()).toBeTruthy();
    expect(screen.getByText("Leave empty to use the dashboard's setting")).toBeTruthy();
    expect(screen.getByRole('group', { name: 'Counts as up' })).toBeTruthy();
    expect(screen.getByRole('radio', { name: 'Normal (any working answer, including one that asks for a sign-in)' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'Only these answer codes' })).toBeTruthy();
    expect(codes()).toBeNull();
    expect(must()).toBeTruthy();
    expect(screen.getByText('Exact text, any capitals. Looks in the first 256 KB of the page.')).toBeTruthy();
  });

  it('renders only the timeout for an ssh tile', () => {
    mount({ ssh: true });
    expect(timeout()).toBeTruthy();
    expect(screen.queryByRole('group', { name: 'Counts as up' })).toBeNull();
    expect(screen.queryByLabelText('Page must contain')).toBeNull();
  });

  it('a bad code list shows the parser message; Normal hides it and clears the error', async () => {
    const { component } = mount({ upMode: 'custom', upCodes: '200-' });
    expect(codes()).toBeTruthy();
    expect(screen.getByRole('alert').textContent).toMatch(/isn't a code or range/);
    await fireEvent.click(screen.getByRole('radio', { name: /^Normal/ }));
    expect(codes()).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
    void component;
  });

  it.each(['0', '121', '1.5'])('timeout %s is refused', async (v) => {
    mount();
    await fireEvent.input(timeout(), { target: { value: v } });
    expect(screen.getByRole('alert').textContent).toBe('Enter a whole number of seconds from 1 to 120.');
  });

  it('valid timeout and empty timeout show no error', async () => {
    mount({ timeoutSeconds: '20' });
    expect(screen.queryByRole('alert')).toBeNull();
    await fireEvent.input(timeout(), { target: { value: '120' } }); // as long as the dashboard's and the global wait
    expect(screen.queryByRole('alert')).toBeNull();
    await fireEvent.input(timeout(), { target: { value: '' } });
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('whitespace-only text and over 200 characters are refused', async () => {
    mount();
    await fireEvent.input(must(), { target: { value: '   ' } });
    expect(screen.getByRole('alert')).toBeTruthy();
    await fireEvent.input(must(), { target: { value: 'x'.repeat(201) } });
    expect(screen.getByRole('alert').textContent).toMatch(/200/);
    await fireEvent.input(must(), { target: { value: 'x'.repeat(200) } });
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('an empty list under "Only these answer codes" is refused in words, and a code clears it (A35-3)', async () => {
    mount();
    await fireEvent.click(screen.getByRole('radio', { name: 'Only these answer codes' }));
    expect(screen.getByRole('alert').textContent).toBe('Enter at least one answer code, or choose Normal');
    await fireEvent.input(codes()!, { target: { value: '   ' } });
    expect(screen.getByRole('alert').textContent).toBe('Enter at least one answer code, or choose Normal');
    await fireEvent.input(codes()!, { target: { value: '404' } });
    expect(screen.queryByRole('alert')).toBeNull();
    await fireEvent.input(codes()!, { target: { value: '' } });
    await fireEvent.click(screen.getByRole('radio', { name: /^Normal/ }));
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('an ssh tile ignores an invalid hidden code list', () => {
    mount({ ssh: true, upMode: 'custom', upCodes: 'abc' });
    expect(screen.queryByRole('alert')).toBeNull();
  });
});
