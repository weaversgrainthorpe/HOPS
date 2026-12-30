import { describe, it, expect } from 'vitest';
import { validateMatch } from './validation';
import newPasswordCases from '../../../../backend/internal/auth/testdata/new_password_cases.json';

describe('validateMatch', () => {
	it('passes when values match', () => {
		expect(validateMatch('foo', 'foo').valid).toBe(true);
	});

	it('fails when values differ', () => {
		const result = validateMatch('foo', 'bar');
		expect(result.valid).toBe(false);
	});

	it('uses custom field name in message', () => {
		const result = validateMatch('foo', 'bar', 'passwords');
		expect(result.message).toContain('passwords');
	});

	it('treats empty strings as matching', () => {
		expect(validateMatch('', '').valid).toBe(true);
	});

	it('is case-sensitive', () => {
		expect(validateMatch('Foo', 'foo').valid).toBe(false);
	});
});

// Task 187 review F6: THE new-password rule (8 to 72 characters, bcrypt's 72-byte limit), shared by Change
// password and the Restore dialog, as the server's auth.ValidateNewPassword.
describe('validateNewPassword', () => {
  it('8 to 72 characters, counted as the server counts them', async () => {
    const { validateNewPassword } = await import('./validation');
    expect(validateNewPassword('1234567').valid).toBe(false);
    expect(validateNewPassword('12345678').valid).toBe(true);
    expect(validateNewPassword('x'.repeat(72)).valid).toBe(true);
    // The maximum is in bytes (bcrypt's), so the words say fewer fit with accents or emoji, as the server's do.
    expect(validateNewPassword('x'.repeat(73))).toEqual({ valid: false, message: 'The password must be at most 72 characters (fewer if it has accents or emoji).' });
    expect(validateNewPassword('😀'.repeat(19))).toEqual({ valid: false, message: 'The password must be at most 72 characters (fewer if it has accents or emoji).' });
    // Task 5.A8c (S1): each problem as a sentence.
    expect(validateNewPassword('short')).toEqual({ valid: false, message: 'The password must be at least 8 characters.' });
    expect(validateNewPassword('')).toEqual({ valid: false, message: 'Type a new password.' });
    expect(validateMatch('a', 'b', 'passwords')).toEqual({ valid: false, message: 'The passwords do not match.' });
    expect(validateNewPassword('é'.repeat(37)).valid).toBe(false); // 74 bytes
  });
});

// THE new-password rule's shared cases, run by the server's tests too (decision 16):
// backend/internal/auth/testdata/new_password_cases.json.

describe('validateNewPassword: the shared cases (new_password_cases.json)', () => {
  it('gives the server\'s answer for every case', async () => {
    const { validateNewPassword } = await import('./validation');
    expect(newPasswordCases.cases.length).toBeGreaterThan(0);
    for (const c of newPasswordCases.cases as { text: string; repeat?: number; valid: boolean; why: string }[]) {
      expect(validateNewPassword(c.text.repeat(c.repeat ?? 1)).valid, c.why).toBe(c.valid);
    }
  });
});
