// The app's own copy of an agent: downloaded when the user asks for it, checked against its pinned
// checksum, and unpacked in the app's data folder.
import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { createWriteStream, existsSync } from 'node:fs';
import {
  access, constants, mkdir, rename, rm,
} from 'node:fs/promises';
import path from 'node:path';
import { Readable } from 'node:stream';
import { pipeline } from 'node:stream/promises';
import type { ReadableStream } from 'node:stream/web';
import { promisify } from 'node:util';
import type { AgentInstallState } from '../bridge';

export interface AgentRelease {
  name: string;
  version: string;
  /** The program to run, at the top of the archive. */
  program: string;
  url: string;
  bytes: number;
  sha256: string;
}

/** What a download needs of fetch. Electron's own follows the system's proxy settings. */
export type Fetch = (url: string, init: { signal: AbortSignal }) => Promise<Response>;

const STALLED_MS = 30_000;

export class AgentInstall {
  private current: AgentInstallState;
  private readonly dir: string;

  /** `agentsDir` holds a folder for each agent, with one for each version in it. */
  constructor (
    private readonly release: AgentRelease,
    agentsDir: string,
    private readonly fetch: Fetch,
    private readonly onChange: (state: AgentInstallState) => void,
  ) {
    this.dir = path.join(agentsDir, release.name, release.version);
    this.current = existsSync(this.program) ? { state: 'installed' } : { state: 'missing', bytes: release.bytes };
  }

  get state (): AgentInstallState { return this.current; }

  get version (): string { return this.release.version; }

  get program (): string { return path.join(this.dir, this.release.program); }

  /** Installs the agent, unless it is installed or being installed. A failure is in the state. */
  async install (): Promise<void> {
    if (this.current.state !== 'missing' && this.current.state !== 'failed') return;
    const { bytes } = this.release;
    // Everything happens beside the folder, and a rename ends it: a folder that is there is complete.
    const partial = `${this.dir}.partial`;
    const archive = path.join(partial, 'archive');
    const unpacked = path.join(partial, 'unpacked');
    this.change({ state: 'downloading', received: 0, bytes });
    try {
      await rm(partial, { recursive: true, force: true }); // one the app quit in the middle of
      await mkdir(unpacked, { recursive: true });
      await this.download(archive);
      this.change({ state: 'unpacking' });
      // tar reads the .tar.gz on Linux, and macOS's reads the .zip there.
      await promisify(execFile)('tar', ['-xf', archive, '-C', unpacked]);
      await access(path.join(unpacked, this.release.program), constants.X_OK);
      await rm(this.dir, { recursive: true, force: true });
      await rename(unpacked, this.dir);
      this.change({ state: 'installed' });
    } catch (err) {
      this.change({ state: 'failed', problem: (err as Error).message, bytes });
    } finally {
      await rm(partial, { recursive: true, force: true }).catch(() => {});
    }
  }

  private async download (file: string): Promise<void> {
    const { url, bytes, sha256 } = this.release;
    const stalled = new AbortController();
    const stall = setTimeout(() => stalled.abort(), STALLED_MS);
    const hash = createHash('sha256');
    let received = 0;
    let percent = 0;
    const count = async function* (this: AgentInstall, chunks: AsyncIterable<Uint8Array>) {
      for await (const chunk of chunks) {
        stall.refresh();
        hash.update(chunk);
        received += chunk.length;
        const now = Math.floor((received / bytes) * 100);
        if (now > percent) this.change({ state: 'downloading', received, bytes });
        percent = now;
        yield chunk;
      }
    }.bind(this);
    try {
      const response = await this.fetch(url, { signal: stalled.signal });
      if (!response.ok || !response.body) throw new Error(`the server answered ${response.status}`);
      await pipeline(Readable.fromWeb(response.body as ReadableStream<Uint8Array>), count, createWriteStream(file));
    } catch (err) {
      const why = stalled.signal.aborted ? 'nothing arrived for 30 seconds' : (err as Error).message;
      throw new Error(`The download stopped: ${why}. Check your internet connection, then try again.`);
    } finally {
      clearTimeout(stall);
    }
    if (hash.digest('hex') !== sha256) throw new Error("The downloaded file isn't the one this app expects, so it wasn't installed. Try again.");
  }

  private change (state: AgentInstallState): void {
    this.current = state;
    this.onChange(state);
  }
}
