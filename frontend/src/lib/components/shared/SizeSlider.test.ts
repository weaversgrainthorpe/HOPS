import { describe, it, expect, vi } from 'vitest';
import { render, screen, fireEvent } from '@testing-library/svelte';
import userEvent from '@testing-library/user-event';
import SizeSlider from './SizeSlider.svelte';

describe('SizeSlider', () => {
  it('slider shows the size name', () => {
    render(SizeSlider, { props: { value: 'smallplus', label: 'Size' } });
    const r = screen.getByRole('slider', { name: 'Size' }) as HTMLInputElement;
    expect(r.getAttribute('aria-valuetext')).toBe('Small+');
    expect([r.min, r.max, r.step, r.value]).toEqual(['0', '4', '1', '1']);
    expect(screen.getByText('Small')).toBeTruthy();
    expect(screen.getByText('Medium')).toBeTruthy();
    expect(screen.getByText('Large')).toBeTruthy();
  });

  it('every stop has its name', () => {
    const names = ['Small', 'Small+', 'Medium', 'Medium+', 'Large'];
    const keys = ['small', 'smallplus', 'medium', 'mediumplus', 'large'] as const;
    keys.forEach((k, i) => {
      const { unmount } = render(SizeSlider, { props: { value: k } });
      expect(screen.getByRole('slider').getAttribute('aria-valuetext')).toBe(names[i]);
      unmount();
    });
  });

  it('arrow keys step one size', async () => {
    const onchange = vi.fn();
    render(SizeSlider, { props: { value: 'medium', onchange } });
    const r = screen.getByRole('slider');
    r.focus();
    await userEvent.keyboard('{ArrowRight}');
    expect(onchange).toHaveBeenLastCalledWith('mediumplus');
  });

  it('input event reports the chosen size, and an unchanged value reports nothing', async () => {
    const onchange = vi.fn();
    render(SizeSlider, { props: { value: 'medium', onchange } });
    const r = screen.getByRole('slider');
    await fireEvent.input(r, { target: { value: '0' } });
    expect(onchange).toHaveBeenCalledWith('small');
    onchange.mockClear();
    await fireEvent.input(r, { target: { value: '2' } });
    expect(onchange).not.toHaveBeenCalled();
  });
});
