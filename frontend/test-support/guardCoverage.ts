// GUARDS G1-G3 for the vitest consistency guards (frontend/src/lib/*Guard*.test.ts and their
// sisters), shared so every guard file gets the same three things by importing this:
// - every test in the file must assert something (expect.hasAssertions): a test emptied of its
//   checks fails instead of passing over nothing;
// - guardCoverage says how much the guard looked at, and fails when it looked at too little;
// - scripts/check-tenets.sh reads the "[guard] …" lines to print each guard's coverage, and its
//   planted-violation canaries prove each guard can fail.
//
// This file lives outside src/ on purpose: the guards walk src/, and a helper there would be
// scanned as shipped code.
import { beforeEach, expect } from 'vitest';

beforeEach(() => {
  expect.hasAssertions();
});

export function guardCoverage(guard: string, files: readonly string[], atLeast: number): void {
  expect(
    files.length,
    `${guard} looked at ${files.length} files, fewer than the ${atLeast} it always has: it would pass over nothing`
  ).toBeGreaterThanOrEqual(atLeast);
  console.log(`[guard] ${guard}: ${files.length} files scanned`);
}
