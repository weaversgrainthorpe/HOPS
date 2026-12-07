// everyLine logs one sentence a reader sees, as a test produced it, for the "Every line, as the reader sees it" list
// (review 3.6c list r17, R17-5): the list is made from the test run's output, so each line is the code's own words.
export function everyLine(name: string, text: string): void {
  console.log(`EVERYLINE (${name}): ${text}`);
}
