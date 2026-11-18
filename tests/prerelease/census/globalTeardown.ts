// After a census run: build the report and the gallery from what the run wrote, and say where.
import { buildReport } from './report';

export default function globalTeardown() {
  const { reportPath, galleryPath, summary } = buildReport();
  console.log(`\n${summary}\nCensus report:  ${reportPath}\nCensus gallery: ${galleryPath}\n`);
}
