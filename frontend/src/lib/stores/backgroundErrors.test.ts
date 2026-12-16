import { describe, it, expect, beforeEach, vi, afterEach } from 'vitest';
import { get } from 'svelte/store';
import { failedBackgroundPictures, reportBackgroundError, clearBackgroundErrors } from './backgroundErrors';
import { toast } from './toast';

describe('background error reporting', () => {
  beforeEach(() => {
    clearBackgroundErrors();
    toast.clear();
  });
  afterEach(() => vi.restoreAllMocks());

  it('records the url, logs it, and never toasts (view mode stays quiet)', () => {
    const err = vi.spyOn(console, 'error').mockImplementation(() => {});
    const toastErr = vi.spyOn(toast, 'error');
    reportBackgroundError('/pictures/gone.jpg');
    expect(get(failedBackgroundPictures)).toEqual(['/pictures/gone.jpg']);
    expect(err).toHaveBeenCalledWith('Background image could not be shown', '/pictures/gone.jpg');
    expect(toastErr).not.toHaveBeenCalled();
  });

  it('reports each url once', () => {
    const err = vi.spyOn(console, 'error').mockImplementation(() => {});
    reportBackgroundError('/pictures/a.jpg');
    reportBackgroundError('/pictures/a.jpg');
    reportBackgroundError('/pictures/b.jpg');
    expect(err).toHaveBeenCalledTimes(2);
    expect(get(failedBackgroundPictures)).toEqual(['/pictures/a.jpg', '/pictures/b.jpg']);
  });
});
