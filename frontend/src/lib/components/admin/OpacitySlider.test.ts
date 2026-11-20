import { describe, it, expect } from 'vitest';
import { render } from '@testing-library/svelte';
import OpacitySlider from './OpacitySlider.svelte';
import SizeSlider from '../shared/SizeSlider.svelte';

// Task 94e: every slider in HOPS has the one compact layout.
describe('slider layout is shared', () => {
  it('OpacitySlider: track, end words and hint use the shared classes', () => {
    const { container } = render(OpacitySlider, { props: { onSelect: () => {}, hint: 'What it does.' } });
    expect(container.querySelector('input[type="range"].range-control')).not.toBeNull();
    const ends = container.querySelector('.range-ends');
    expect(ends?.textContent).toContain('See-through');
    expect(ends?.textContent).toContain('Solid');
    expect(container.querySelector('p.hint.range-hint')?.textContent).toBe('What it does.');
  });
  it('SizeSlider: its track uses the same shared class', () => {
    const { container } = render(SizeSlider, { props: { value: 'medium' } });
    expect(container.querySelector('input[type="range"].range-control')).not.toBeNull();
  });
});
