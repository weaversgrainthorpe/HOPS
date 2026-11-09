import { spawn, type ChildProcess } from 'node:child_process';
import * as fs from 'node:fs';
import * as net from 'node:net';
import * as os from 'node:os';
import * as path from 'node:path';
import { fileURLToPath } from 'node:url';

// The real HOPS helper, built with -tags dev (start-test-server.sh builds it as
// helper/hops-helper-testdev), started for one spec:
//   --test-auto-allow   every Connect is allowed at once (no window), settings temporary;
//   --folder <dir>      a fresh HOPS actions folder holding the spec's synthetic files;
//   --test-time-scale N stopAfter durations divided by N (ruling R-a).
// It runs with a temporary HOME, XDG_CONFIG_HOME and TMPDIR (process env for test isolation, not a
// setting), so its lock, run file, log and temporary settings never touch the real ~/.config/hops-helper.
// It listens on the real helper ports (47821-47823): if anything already answers there, the
// spec fails loudly instead of talking to a helper that isn't this one.

const REPO = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..');
export const HELPER_BIN = path.join(REPO, 'helper/hops-helper-testdev');
export const HELPER_PORTS = [47821, 47822, 47823];

export interface FakeHelperFile {
  content: string;
  /** File mode, e.g. 0o755 for an executable script. Default 0o644. */
  mode?: number;
}

export interface FakeHelper {
  port: number;
  /** The HOPS actions folder (absolute). */
  folder: string;
  /** The temporary HOME. */
  home: string;
  /** Everything the helper printed so far (for failure messages). */
  output(): string;
  stop(): Promise<void>;
}

function portAnswers(port: number): Promise<boolean> {
  return new Promise((resolve) => {
    const s = net.connect({ host: '127.0.0.1', port });
    s.once('connect', () => {
      s.destroy();
      resolve(true);
    });
    s.once('error', () => resolve(false));
    s.setTimeout(1000, () => {
      s.destroy();
      resolve(true); // something is there but silent: still not free
    });
  });
}

/** Fails unless no program listens on any helper port (e.g. a real helper on this computer). */
export async function assertHelperPortsFree(): Promise<void> {
  for (const p of HELPER_PORTS) {
    if (await portAnswers(p)) {
      throw new Error(
        `Port ${p} on 127.0.0.1 is already in use (a HOPS helper or another program). ` +
          'The helper e2e needs 47821-47823 free so it never talks to a helper that is not its own: stop that program first.',
      );
    }
  }
}

export async function startFakeHelper(
  opts: { files?: Record<string, FakeHelperFile>; timeScale?: number } = {},
): Promise<FakeHelper> {
  if (!fs.existsSync(HELPER_BIN)) {
    throw new Error(
      `${HELPER_BIN} is missing: build it with (cd helper && go build -tags dev -o hops-helper-testdev ./cmd/hops-helper)`,
    );
  }
  await assertHelperPortsFree();

  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'hops-helper-e2e-'));
  const configHome = path.join(home, '.config');
  const folder = path.join(home, 'HOPS actions');
  const tmp = path.join(home, 'tmp');
  fs.mkdirSync(configHome, { recursive: true });
  fs.mkdirSync(tmp, { recursive: true });
  fs.mkdirSync(folder, { recursive: true });
  for (const [name, f] of Object.entries(opts.files ?? {})) {
    const p = path.join(folder, name);
    fs.writeFileSync(p, f.content);
    fs.chmodSync(p, f.mode ?? 0o644);
  }

  const args = ['--test-auto-allow', '--folder', folder];
  if (opts.timeScale !== undefined) args.push('--test-time-scale', String(opts.timeScale));
  const child: ChildProcess = spawn(HELPER_BIN, args, {
    // TMPDIR too: the dev helper keeps its temporary settings in os.MkdirTemp, so even a helper killed
    // with SIGKILL (which can't tidy up) leaves nothing outside the temporary HOME removed below.
    env: { ...process.env, HOME: home, XDG_CONFIG_HOME: configHome, TMPDIR: tmp },
    stdio: ['ignore', 'pipe', 'pipe'],
  });
  let out = '';
  child.stdout?.on('data', (d) => (out += d));
  child.stderr?.on('data', (d) => (out += d));
  const exited = new Promise<number | null>((resolve) => child.once('exit', (code) => resolve(code)));

  const cleanup = () => fs.rmSync(home, { recursive: true, force: true });
  const port = await new Promise<number>((resolve, reject) => {
    const deadline = setTimeout(() => {
      child.kill('SIGKILL');
      reject(new Error(`The dev HOPS helper didn't start within 10 s. Its output:\n${out}`));
    }, 10_000);
    const look = () => {
      const m = /on http:\/\/127\.0\.0\.1:(\d+)/.exec(out);
      if (m) {
        clearTimeout(deadline);
        resolve(Number(m[1]));
      }
    };
    child.stdout?.on('data', look);
    child.stderr?.on('data', look);
    void exited.then((code) => {
      clearTimeout(deadline);
      reject(new Error(`The dev HOPS helper exited (code ${code}) before it was listening. Its output:\n${out}`));
    });
  }).catch((e) => {
    cleanup();
    throw e;
  });

  let stopped = false;
  return {
    port,
    folder,
    home,
    output: () => out,
    async stop() {
      if (stopped) return;
      stopped = true;
      if (child.exitCode === null && child.signalCode === null) {
        child.kill('SIGTERM');
        const t = setTimeout(() => child.kill('SIGKILL'), 5000);
        await exited;
        clearTimeout(t);
      }
      cleanup();
    },
  };
}
