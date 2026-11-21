// Shared color constants for consistent theming across the application
// These colors follow the Tailwind CSS color palette naming convention

// Semantic colors for status and feedback
export const COLORS = {
  // Error/Danger states
  error: {
    DEFAULT: '#ef4444', // red-500
    light: '#f87171',   // red-400
    dark: '#dc2626',    // red-600
    hover: '#dc2626',   // red-600
  },

  // Warning states
  warning: {
    DEFAULT: '#f59e0b', // amber-500
    light: '#fbbf24',   // amber-400
    dark: '#d97706',    // amber-600
    hover: '#d97706',   // amber-600
  },

  // Success states
  success: {
    DEFAULT: '#10b981', // emerald-500
    light: '#34d399',   // emerald-400
    dark: '#059669',    // emerald-600
    hover: '#059669',   // emerald-600
    alt: '#22c55e',     // green-500 (alternative green)
  },

  // Primary/Info states
  primary: {
    DEFAULT: '#3b82f6', // blue-500
    light: '#60a5fa',   // blue-400
    dark: '#2563eb',    // blue-600
    hover: '#2563eb',   // blue-600
  },

  // Accent colors
  accent: {
    indigo: '#6366f1',  // indigo-500
    violet: '#8b5cf6',  // violet-500
    purple: '#a855f7',  // purple-500
    cyan: '#06b6d4',    // cyan-500
    teal: '#14b8a6',    // teal-500
    lime: '#84cc16',    // lime-500
  },

  // Neutral colors for UI elements
  neutral: {
    white: '#ffffff',
    black: '#000000',
    gray: {
      50: '#f9fafb',
      100: '#f3f4f6',
      200: '#e5e7eb',
      300: '#d1d5db',
      400: '#9ca3af',
      500: '#6b7280',
      600: '#4b5563',
      700: '#374151',
      800: '#1f2937',
      900: '#111827',
    },
  },
} as const;

// Status indicator colors
export const STATUS_COLORS = {
  online: COLORS.success.alt,   // #22c55e
  up: COLORS.success.DEFAULT,   // #10b981
  offline: COLORS.error.DEFAULT, // #ef4444
  down: COLORS.error.DEFAULT,    // #ef4444
  warning: COLORS.warning.DEFAULT, // #f59e0b
  error: COLORS.warning.DEFAULT,   // #f59e0b (for status, error shows as warning)
  unknown: COLORS.warning.DEFAULT, // #f59e0b
  pending: COLORS.neutral.gray[400], // #9ca3af
} as const;

// Helper function to get status color
export function getStatusColor(status: keyof typeof STATUS_COLORS): string {
  return STATUS_COLORS[status] || STATUS_COLORS.unknown;
}

/** A Pinned note's pin colour when none is chosen (Task 111): the colour picker's Red. */
export const PIN_RED = '#ef4444';
