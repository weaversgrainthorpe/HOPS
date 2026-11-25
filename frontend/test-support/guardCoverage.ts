// GUARDS G2 and G3 for the vitest consistency guards (frontend/src/lib/*Guard*.test.ts and their
// sisters): a guard says how much it looked at, and a guard that looked at nothing FAILS instead of
// passing over an empty list. scripts/check-tenets.sh reads the "[guard] …" lines to print each
// guard's coverage, and its planted-violation canaries prove each guard can fail.
//
// This file lives outside src/ on purpose: the guards walk src/, and a helper there would be
// scanned as shipped code.
import { expect } from 'vitest';

export function guardCoverage(guard: string, files: readonly string[], atLeast: number): void {
  expect(
    files.length,
    `${guard} looked at ${files.length} files, fewer than the ${atLeast} it always has: it would pass over nothing`
  ).toBeGreaterThanOrEqual(atLeast);
  console.log(`[guard] ${guard}: ${files.length} files scanned`);
}
