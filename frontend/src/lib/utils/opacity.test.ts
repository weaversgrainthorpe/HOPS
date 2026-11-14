import { describe, it, expect } from 'vitest';
import { clamp01 } from './opacity';

describe('clamp01', () => {
  it('keeps 0–1, clamps outside it, and uses the default for anything not a finite number', () => {
    expect(clamp01(0.4, 1)).toBe(0.4);
    expect(clamp01(-2, 1)).toBe(0);
    expect(clamp01(7, 1)).toBe(1);
    expect(clamp01(undefined, 0.95)).toBe(0.95);
    expect(clamp01('0.5', 1)).toBe(1);
    expect(clamp01(Number.NaN, 1)).toBe(1);
  });
});
