// Runs the anfra binary.
import { execFile, spawn, type ChildProcess } from 'node:child_process';
import { existsSync } from 'node:fs';
import path from 'node:path';

export interface Anfra {
  /** The URL of the `anfra serve` running for the project in `dir`, if there is one. */
  findServer (dir: string): Promise<string | undefined>;
  /** Starts `anfra serve` for the project in `dir`. */
  serve (dir: string): ChildProcess;
}

export function anfraAt (binary: string): Anfra {
  return {
    async findServer (dir) {
      const { server } = JSON.parse(await statusOutput(binary, dir)) as { server: { state: string, url?: string } };
      return server.state === 'not_running' ? undefined : server.url;
    },
    serve: (dir) => spawn(binary, ['serve', '--non-interactive'], { cwd: dir, stdio: ['ignore', 'pipe', 'pipe'] }),
  };
}

// `anfra status` exits 1 when no server runs, with its answer on stdout all the same.
function statusOutput (binary: string, dir: string): Promise<string> {
  return new Promise((resolve, reject) => {
    execFile(binary, ['status', '--json', '--non-interactive'], { cwd: dir, timeout: 10_000 }, (error, stdout, stderr) => {
      if (stdout.trim()) resolve(stdout);
      else if (error?.code === 'ENOENT') reject(new Error(`Couldn't find the anfra program (${binary})`));
      else reject(new Error(`Couldn't run anfra status: ${stderr.trim() || error?.message || 'it wrote nothing'}`));
    });
  });
}

/**
 * The anfra to run: the one ANFRA_DESKTOP_ANFRA_BIN names, else this repo's build (`make build`), else
 * the one on PATH. `appDir` is the desktop app's folder.
 */
export function anfraBinary (appDir: string): string {
  const built = path.join(appDir, '../bin/anfra');
  return process.env.ANFRA_DESKTOP_ANFRA_BIN || (existsSync(built) ? built : 'anfra');
}
