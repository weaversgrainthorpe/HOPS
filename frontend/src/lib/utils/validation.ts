import { PASSWORD_MAX_BYTES, PASSWORD_MIN_CHARACTERS } from '#lib/generated/limits.ts';
// Form validation utilities

export interface ValidationResult {
  valid: boolean;
  message?: string;
}

/**
 * Validates a password
 */
export function validatePassword(password: string, options: {
  minLength?: number;
  requireUppercase?: boolean;
  requireLowercase?: boolean;
  requireNumber?: boolean;
  requireSpecial?: boolean;
} = {}): ValidationResult {
  const {
    minLength = 8,
    requireUppercase = false,
    requireLowercase = false,
    requireNumber = false,
    requireSpecial = false
  } = options;

  if (!password) {
    return { valid: false, message: 'Type a new password.' };
  }

  if (password.length < minLength) {
    return { valid: false, message: `The password must be at least ${minLength} characters.` };
  }

  if (requireUppercase && !/[A-Z]/.test(password)) {
    return { valid: false, message: 'The password must contain an uppercase letter.' };
  }

  if (requireLowercase && !/[a-z]/.test(password)) {
    return { valid: false, message: 'The password must contain a lowercase letter.' };
  }

  if (requireNumber && !/\d/.test(password)) {
    return { valid: false, message: 'The password must contain a number.' };
  }

  if (requireSpecial && !/[!@#$%^&*(),.?":{}|<>]/.test(password)) {
    return { valid: false, message: 'The password must contain a special character.' };
  }

  return { valid: true };
}

/**
 * Validates that two values match (e.g., password confirmation)
 */
export function validateMatch(value: string, matchValue: string, fieldName = 'values'): ValidationResult {
  if (value !== matchValue) {
    return { valid: false, message: `The ${fieldName} do not match.` };
  }
  return { valid: true };
}

/** The new-password rule in words, as the password boxes' hints say it (Change password, Restore). */
export const NEW_PASSWORD_WORDS = `${PASSWORD_MIN_CHARACTERS} to ${PASSWORD_MAX_BYTES} characters (fewer if it has accents or emoji)`;

/**
 * THE rule for a new admin password (Task 187 review F6): 8 to 72 characters (the limits are the server's,
 * generated: auth.MinPasswordLength, auth.MaxPasswordBytes), the minimum counted in characters
 * (Unicode code points, as the server counts them), the maximum in bytes as bcrypt counts them. Change password and the Restore dialog both use it, with the same messages.
 * Twin of auth.ValidateNewPassword; shared cases: backend/internal/auth/testdata/new_password_cases.json.
 */
export function validateNewPassword(password: string): ValidationResult {
  // Characters are Unicode code points, as the server counts them (an emoji is one), not UTF-16 units.
  const v = validatePassword(password, { minLength: PASSWORD_MIN_CHARACTERS });
  if (password && [...password].length < PASSWORD_MIN_CHARACTERS) {
    return { valid: false, message: `The password must be at least ${PASSWORD_MIN_CHARACTERS} characters.` };
  }
  // The maximum is bcrypt's, in bytes: a plain letter is one, an accented letter two, an emoji four.
  if (v.valid && new TextEncoder().encode(password).length > PASSWORD_MAX_BYTES) {
    return { valid: false, message: `The password must be at most ${PASSWORD_MAX_BYTES} characters (fewer if it has accents or emoji).` };
  }
  return v;
}
