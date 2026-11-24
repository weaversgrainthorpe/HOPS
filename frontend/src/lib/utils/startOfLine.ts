/** A phrase as the start of a line: "used by 2 tiles" → "Used by 2 tiles". */
export const startOfLine = (s: string): string => s.charAt(0).toUpperCase() + s.slice(1);
