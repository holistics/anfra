// A project's `anfra serve`: the one already running for it, else one the app starts, and stops.
import type { ChildProcess } from 'node:child_process';
import { setTimeout as sleep } from 'node:timers/promises';
import type { ServerInfo } from '../bridge';
import type { Anfra } from './anfra';

export interface ProjectServer {
  info: ServerInfo;
  /** Resolves with the end of the server's log if it stops by itself. Never for one the app didn't start. */
  crashed: Promise<string>;
  /** Stops the server, if the app started it. */
  stop (): Promise<void>;
}

/** The server didn't start. `log` is the end of what it wrote. */
export class ServerStartError extends Error {
  constructor (message: string, readonly log: string) { super(message); }
}

export interface OpenOptions {
  /** Gives up opening, and stops a server started for it. */
  signal: AbortSignal;
  /** The first start unpacks the sidecars, which takes a while. */
  timeoutMs?: number;
  pollMs?: number;
}

/** The server of the project in `dir`, once it answers. */
export async function openProjectServer (
  anfra: Anfra,
  dir: string,
  { signal, timeoutMs = 60_000, pollMs = 200 }: OpenOptions,
): Promise<ProjectServer> {
  const running = await anfra.findServer(dir);
  signal.throwIfAborted();
  if (running) return attachedServer(running);

  const child = new ServerProcess(anfra.serve(dir));
  const deadline = Date.now() + timeoutMs;
  try {
    while (Date.now() < deadline) {
      signal.throwIfAborted();
      // Read before looking: a server that won the start can answer just after the look, as ours exits.
      const exited = child.exited;
      const url = await anfra.findServer(dir);
      if (url) return child.exited ? attachedServer(url) : startedServer(anfra, dir, url, child);
      if (exited) throw new ServerStartError(child.whyExited(), child.log);
      await sleep(pollMs, undefined, { signal });
    }
    throw new ServerStartError(`anfra serve didn't answer within ${timeoutMs / 1000} seconds`, child.log);
  } catch (err) {
    await child.stop();
    throw err;
  }
}

const attachedServer = (url: string): ProjectServer => ({
  info: { url, startedByApp: false },
  crashed: new Promise(() => {}),
  stop: async () => {},
});

function startedServer (anfra: Anfra, dir: string, url: string, child: ServerProcess): ProjectServer {
  return {
    info: { url, startedByApp: true },
    crashed: new Promise((resolve) => {
      void child.exit.then(async () => {
        if (child.stopping) return;
        // Another anfra serve can win the start, and answer, just before this one gives up.
        if (await anfra.findServer(dir).catch(() => undefined)) return;
        resolve(child.log);
      });
    }),
    stop: () => child.stop(),
  };
}

const LOG_LIMIT = 8_000;
const STOP_TIMEOUT_MS = 10_000;

/** An `anfra serve` process, with the end of what it wrote. */
class ServerProcess {
  log = '';
  stopping = false;
  readonly exit: Promise<void>;
  private ended: { code: number | null, error?: Error } | undefined;

  constructor (private readonly child: ChildProcess) {
    const append = (chunk: Buffer) => { this.log = (this.log + chunk.toString()).slice(-LOG_LIMIT); };
    child.stdout?.on('data', append);
    child.stderr?.on('data', append);
    this.exit = new Promise((resolve) => {
      child.once('error', (error) => { this.ended ??= { code: null, error }; resolve(); });
      child.once('close', (code) => { this.ended ??= { code }; resolve(); });
    });
  }

  get exited (): boolean { return this.ended !== undefined; }

  whyExited (): string {
    if (this.ended?.error) return `Couldn't run anfra serve: ${this.ended.error.message}`;
    return `anfra serve stopped while it was starting${this.ended?.code === null ? '' : `, with exit code ${this.ended?.code}`}`;
  }

  /** Asks it to stop, which lets it stop its sidecars too, and kills it if it doesn't. */
  async stop (): Promise<void> {
    this.stopping = true;
    if (this.exited) return;
    this.child.kill('SIGTERM');
    const kill = setTimeout(() => this.child.kill('SIGKILL'), STOP_TIMEOUT_MS);
    await this.exit;
    clearTimeout(kill);
  }
}
