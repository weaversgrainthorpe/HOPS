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

  it('ArrowLeft and ArrowDown step one size smaller', async () => {
    const onchange = vi.fn();
    render(SizeSlider, { props: { value: 'medium', onchange } });
    screen.getByRole('slider').focus();
    await userEvent.keyboard('{ArrowLeft}');
    expect(onchange).toHaveBeenLastCalledWith('smallplus');
    await userEvent.keyboard('{ArrowDown}');
    expect(onchange).toHaveBeenLastCalledWith('smallplus');
  });

  it('does not step past either end', async () => {
    const onchange = vi.fn();
    const { unmount } = render(SizeSlider, { props: { value: 'small', onchange } });
    screen.getByRole('slider').focus();
    await userEvent.keyboard('{ArrowLeft}');
    expect(onchange).not.toHaveBeenCalled();
    unmount();
    render(SizeSlider, { props: { value: 'large', onchange } });
    screen.getByRole('slider').focus();
    await userEvent.keyboard('{ArrowRight}');
    expect(onchange).not.toHaveBeenCalled();
  });

  it('disabled: the control is disabled and keys change nothing', async () => {
    const onchange = vi.fn();
    render(SizeSlider, { props: { value: 'medium', disabled: true, onchange } });
    const r = screen.getByRole('slider') as HTMLInputElement;
    expect(r.disabled).toBe(true);
    await userEvent.type(r, '{ArrowRight}');
    expect(onchange).not.toHaveBeenCalled();
  });

  it('THE slider look: the name and the size in words above it, and Reset to default sets Medium (CA3-10)', async () => {
    const onchange = vi.fn();
    render(SizeSlider, { props: { value: 'large', label: 'Size', hint: 'How big the tile is.', onchange } });
    const r = screen.getByRole('slider', { name: 'Size' }) as HTMLInputElement;
    expect(r.closest('[data-range-field]')?.querySelector('label')?.textContent?.replace(/\s+/g, ' ').trim()).toBe('Size: Large');
    expect(r.getAttribute('aria-describedby')).toBe(screen.getByText('How big the tile is.').id);
    await fireEvent.click(screen.getByRole('button', { name: 'Reset to default: size' }));
    expect(onchange).toHaveBeenCalledWith('medium');
  });
});
