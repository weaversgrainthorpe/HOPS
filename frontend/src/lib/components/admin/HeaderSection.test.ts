import { describe, it, expect } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import HeaderSection from './HeaderSection.svelte';
import type { Header } from '#lib/generated/wire.ts';

// The Edit dashboard dialog's header switches write the header as the server holds it (phase 3.2b step 2;
// owner, 2026-11-30: the left side's choice is kept, "Keep it"): absent = the HOPS logo and the dashboard's name.
function form(header?: Header) {
  const { component } = render(HeaderSection, { header });
  return () => (component as unknown as { value: () => Header | undefined }).value();
}

describe('HeaderSection', () => {
  it('"Show left section" off writes the left side as none', async () => {
    const value = form();
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Show left section' }));
    expect(value()).toEqual({ left: 'none' });
  });

  it('each switch has its On or Off word, which follows its box', async () => {
    form();
    const word = (name: string) => screen.getByRole('checkbox', { name }).closest('label')!.textContent!.trim();
    expect(word('Show left section')).toBe('On');
    expect(word('Show centre title')).toBe('On');
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Show centre title' }));
    expect(word('Show centre title')).toBe('Off');
    expect(word('Show left section')).toBe('On');
  });

  it('a custom left text writes the left side as its own; emptied, the HOPS logo (absent)', async () => {
    const value = form();
    await fireEvent.input(screen.getByLabelText('Custom text (optional)'), { target: { value: ' Our flat ' } });
    expect(value()).toEqual({ left: 'own', leftText: 'Our flat' });
    await fireEvent.input(screen.getByLabelText('Custom text (optional)'), { target: { value: '' } });
    expect(value()).toBeUndefined();
  });

  it('opens on the stored header: a left side switched off shows unticked; switched back on it shows its text', async () => {
    const value = form({ left: 'none', title: 'own', titleText: 'Home lab' });
    const left = screen.getByRole('checkbox', { name: 'Show left section' }) as HTMLInputElement;
    expect(left.checked).toBe(false);
    expect((screen.getByLabelText('Custom title (optional)') as HTMLInputElement).value).toBe('Home lab');
    await fireEvent.click(left);
    expect(value()).toEqual({ title: 'own', titleText: 'Home lab' });
  });

  it('"Show centre title" off writes the title as none; a text typed while it is off is sent for the save to leave out and say so', async () => {
    const value = form({ title: 'own', titleText: 'Home lab' });
    await fireEvent.click(screen.getByRole('checkbox', { name: 'Show centre title' }));
    expect(value()).toEqual({ title: 'none', titleText: 'Home lab' });
  });

  // Task 8.62: the dot shows for all 3 (BackendStatus.svelte), in the dot's own words for each (BackendStatus.test.ts has them).
  it('the hint names each case in which the connection dot still appears', () => {
    form();
    const hint = screen.getByRole('checkbox', { name: 'Show left section' }).closest('.form-group')!.querySelector('small')!;
    expect(hint.textContent!.replace(/\s+/g, ' ').trim()).toBe(
      "Without the HOPS logo (section hidden or custom text), the connection dot only appears if your browser can't reach HOPS, or HOPS is slow to answer or having problems."
    );
  });

  it('nothing changed: the stored header, untouched', () => {
    const stored: Header = { left: 'own', leftText: 'Our flat' };
    expect(form(stored)()).toBe(stored);
  });
});
