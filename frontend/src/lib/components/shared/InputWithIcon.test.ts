import { describe, it, expect, vi } from 'vitest';
import { readFileSync } from 'node:fs';
import { render, screen } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import InputWithIconHarness from './InputWithIconHarness.svelte';

describe('InputWithIcon', () => {
  it('holds the icon button inside the box, named, and clicking it works without touching the text', async () => {
    const onclick = vi.fn();
    const { container } = render(InputWithIconHarness, { props: { value: 'https://a.example/', onclick } });
    const box = container.querySelector('.input-with-icon') as HTMLElement;
    expect(box.querySelector('input')).toHaveValue('https://a.example/');
    const btn = screen.getByRole('button', { name: 'Open thing' });
    expect(box.contains(btn)).toBe(true);
    await userEvent.setup().click(btn);
    expect(onclick).toHaveBeenCalledTimes(1);
    expect(box.querySelector('input')).toHaveValue('https://a.example/');
  });

  it('pads the box so its text never runs under the icon, and the icon is at least 24px', () => {
    const css = readFileSync('src/lib/components/shared/InputWithIcon.svelte', 'utf8');
    const pad = css.match(/padding-right:\s*([\d.]+)rem/);
    const icon = css.match(/\.field-icon[^}]*?width:\s*([\d.]+)rem/s);
    const right = css.match(/\.field-end\s*\{[^}]*right:\s*([\d.]+)rem/);
    expect(Number(pad?.[1]) * 16).toBeGreaterThanOrEqual((Number(icon?.[1]) + Number(right?.[1])) * 16);
    expect(Number(icon?.[1]) * 16).toBeGreaterThanOrEqual(24);
  });
});
