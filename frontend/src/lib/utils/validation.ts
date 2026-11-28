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
    return { valid: false, message: 'Password is required' };
  }

  if (password.length < minLength) {
    return { valid: false, message: `Password must be at least ${minLength} characters` };
  }

  if (requireUppercase && !/[A-Z]/.test(password)) {
    return { valid: false, message: 'Password must contain an uppercase letter' };
  }

  if (requireLowercase && !/[a-z]/.test(password)) {
    return { valid: false, message: 'Password must contain a lowercase letter' };
  }

  if (requireNumber && !/\d/.test(password)) {
    return { valid: false, message: 'Password must contain a number' };
  }

  if (requireSpecial && !/[!@#$%^&*(),.?":{}|<>]/.test(password)) {
    return { valid: false, message: 'Password must contain a special character' };
  }

  return { valid: true };
}

/**
 * Validates that two values match (e.g., password confirmation)
 */
export function validateMatch(value: string, matchValue: string, fieldName = 'values'): ValidationResult {
  if (value !== matchValue) {
    return { valid: false, message: `The ${fieldName} do not match` };
  }
  return { valid: true };
}

/**
 * THE rule for a new admin password (Task 187 review F6): 8 to 72 characters, the minimum counted in characters
 * (Unicode code points, as the server counts them), the maximum in bytes as bcrypt counts them. Change password and the Restore dialog both use it, with the same messages.
 * Twin of auth.ValidateNewPassword; shared cases: backend/internal/auth/testdata/new_password_cases.json.
 */
export function validateNewPassword(password: string): ValidationResult {
  // Characters are Unicode code points, as the server counts them (an emoji is one), not UTF-16 units.
  const v = validatePassword(password, { minLength: 8 });
  if (password && [...password].length < 8) return { valid: false, message: 'Password must be at least 8 characters' };
  if (v.valid && new TextEncoder().encode(password).length > 72) {
    return { valid: false, message: 'Password must be at most 72 characters' };
  }
  return v;
}
