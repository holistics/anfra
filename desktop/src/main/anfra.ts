// Runs the anfra binary.
import { execFile, spawn, type ChildProcess } from 'node:child_process';
import { existsSync } from 'node:fs';
import path from 'node:path';
import type { RepoSetting, SettingValue } from '../bridge';
import { settingsFrom, type ShownConfig } from './repoSettings';

export interface Anfra {
  /**
   * Sets up a project in the folder `dir`, with anfra's sample project in it if asked, which it downloads. It
   * keeps every file that is there, and only adds lines to some. Fails with anfra's own message.
   */
  init (dir: string, options?: { sample?: boolean, signal?: AbortSignal }): Promise<void>;
  /** Adds the file for the project's data sources, from the example the team committed if there is one, and keeps it out of Git. */
  initDataSources (dir: string): Promise<void>;
  /** Runs SQL on a data source. Fails with the database's own message. */
  query (dir: string, query: { dataSource: string, sql: string, signal: AbortSignal }): Promise<void>;
  /** The project's settings, from its files and anfra's defaults. */
  settings (dir: string): Promise<RepoSetting[]>;
  /** Changes a setting in the project's file, or takes it out without a value. `needsRestart` is whether a server that runs uses it only once it restarts. */
  changeSetting (dir: string, key: string, value?: SettingValue): Promise<{ needsRestart: boolean }>;
  /** The version of anfra itself. */
  version (): Promise<string>;
  /** The URL of the `anfra serve` running for the project in `dir`, if there is one. */
  findServer (dir: string): Promise<string | undefined>;
  /** Starts `anfra serve` for the project in `dir`. */
  serve (dir: string): ChildProcess;
}

export function anfraAt (binary: string): Anfra {
  return {
    async init (dir, { sample, signal } = {}) {
      await run(binary, ['init', sample ? '--example' : '--yes'], { cwd: dir, signal });
    },
    async initDataSources (dir) { await run(binary, ['init', '--data-sources', '--yes'], { cwd: dir }); },
    async query (dir, { dataSource, sql, signal }) {
      await run(binary, ['query', '--lang=sql', `--data-source=${dataSource}`, sql], { cwd: dir, signal });
    },
    async settings (dir) {
      return settingsFrom(JSON.parse(await run(binary, ['config', 'show', '--with-schema'], { cwd: dir })) as ShownConfig);
    },
    async changeSetting (dir, key, value) {
      const values = [value ?? []].flat().map(String);
      const args = values.length ? ['config', 'set', key, ...values] : ['config', 'unset', key]; // no list is set to nothing
      const { needs_restart: needsRestart } = JSON.parse(await run(binary, args, { cwd: dir })) as { needs_restart: boolean };
      return { needsRestart };
    },
    async version () {
      return (JSON.parse(await run(binary, ['version'])) as { version: string }).version;
    },
    async findServer (dir) {
      const { server } = JSON.parse(await statusOutput(binary, dir)) as { server: { state: string, url?: string } };
      return server.state === 'not_running' ? undefined : server.url;
    },
    serve: (dir) => spawn(binary, ['serve', '--non-interactive'], { cwd: dir, stdio: ['ignore', 'pipe', 'pipe'] }),
  };
}

/** What the command writes to stdout, as JSON. Fails with the message of anfra's own error. */
function run (binary: string, args: string[], options: { cwd?: string, signal?: AbortSignal } = {}): Promise<string> {
  return new Promise((resolve, reject) => {
    execFile(binary, [...args, '--json', '--non-interactive'], options, (error, stdout, stderr) => {
      if (!error) resolve(stdout);
      else if (options.signal?.aborted) reject(error);
      else if (error.code === 'ENOENT') reject(notFound(binary));
      else reject(new Error(errorMessage(stderr) ?? `Couldn't run anfra ${args[0]}: ${stderr.trim() || error.message}`));
    });
  });
}

// `anfra status` exits 1 when no server runs, with its answer on stdout all the same.
function statusOutput (binary: string, dir: string): Promise<string> {
  return new Promise((resolve, reject) => {
    execFile(binary, ['status', '--json', '--non-interactive'], { cwd: dir, timeout: 10_000 }, (error, stdout, stderr) => {
      if (stdout.trim()) resolve(stdout);
      else if (error?.code === 'ENOENT') reject(notFound(binary));
      else reject(new Error(`Couldn't run anfra status: ${stderr.trim() || error?.message || 'it wrote nothing'}`));
    });
  });
}

const notFound = (binary: string) => new Error(`Couldn't find the anfra program (${binary})`);

/** The message of the error that a command with --json wrote, if it wrote one. */
function errorMessage (stderr: string): string | undefined {
  try {
    return (JSON.parse(stderr) as { error?: { message?: string } }).error?.message;
  } catch {
    return undefined;
  }
}

/**
 * The anfra to run: the one ANFRA_DESKTOP_ANFRA_BIN names, else this repo's build (`make build`), else
 * the one on PATH. `appDir` is the desktop app's folder.
 */
export function anfraBinary (appDir: string): string {
  const built = path.join(appDir, '../bin/anfra');
  return process.env.ANFRA_DESKTOP_ANFRA_BIN || (existsSync(built) ? built : 'anfra');
}
