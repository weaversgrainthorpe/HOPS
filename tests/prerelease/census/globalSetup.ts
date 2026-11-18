// Before a census run: delete the previous run's output FIRST, so a run that fails part-way can
// never leave older screenshots or findings standing in for new ones (the stale-data rule).
import * as fs from 'node:fs';
import { DATA_DIR, OUT_DIR, RUN_FILE, SHOTS_DIR } from './paths';
import { STATES } from './states';

export default function globalSetup() {
  fs.rmSync(OUT_DIR, { recursive: true, force: true });
  fs.mkdirSync(DATA_DIR, { recursive: true });
  fs.mkdirSync(SHOTS_DIR, { recursive: true });
  fs.writeFileSync(RUN_FILE, JSON.stringify({ status: 'running', startedAt: new Date().toISOString(), states: STATES.length }, null, 2));
}
