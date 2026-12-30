// What the appserve frontend asks its server: the appserve backend's routes (/appserve/…), and the
// core API (/api) through the Anfra SDK's client, as any client of anfra does.
import { coreClient, loadDatasets } from '@holistics/anfra-sdk/api';
import type {
  AppConsoleEvent, AppErrorEvent, DatasetDescriptor, User,
} from '@holistics/anfra-sdk/common';
import type { CatalogEntry } from './catalog';

export const api = coreClient('/api');

/**
 * What the frontend starts from: the repo, who reads it, whether it live-reloads, the origins its
 * Data Apps may load from beyond the SDK's own, the SDK plugins they get beside core, and the
 * problems reading those settings.
 */
export interface Context {
  repo: { name: string };
  reader: User;
  watch: boolean;
  allowOrigins: string[];
  /** The SDK plugins the repo's settings leave on, by name: core is always installed, so never here. */
  plugins: string[];
  problems: AmlProblem[];
  /** Whether to send the Data Apps' reports to anfra.log: not with `ANFRA_NO_APP_LOGS`. */
  appLogs: boolean;
  /** Whether this page can update anfra; `updateBlocked` says why not, when the server says. */
  canUpdate: boolean;
  updateBlocked?: string;
}

async function json<T> (path: string): Promise<T> {
  const response = await fetch(path);
  if (!response.ok) throw new Error(`The server answered ${response.status}.`);
  return response.json() as Promise<T>;
}

export const context = () => json<Context>('/appserve/context');
export const catalog = () => json<CatalogEntry[]>('/appserve/apps');
/**
 * What each Data App is provisioned with: every dataset that could be loaded. With the problems
 * of the ones that couldn't, or that are incomplete, such as a data source the repo doesn't
 * configure; the files that do not compile are left to `problems`.
 */
export async function datasets (): Promise<{ datasets: Record<string, DatasetDescriptor>, problems: AmlProblem[] }> {
  const loaded = await loadDatasets(api);
  return {
    datasets: loaded.datasets,
    problems: loaded.diagnostics.filter((d) => !d.filePath).map((d) => ({ message: d.message })),
  };
}

/** A Data App definition, as written. */
export async function definition (path: string): Promise<string> {
  const file = path.split('/').map(encodeURIComponent).join('/');
  const response = await fetch(`/appserve/files/${file}`);
  if (!response.ok) throw new Error(`Couldn't read ${path}: the server answered ${response.status}.`);
  return response.text();
}

/**
 * Write a Data App's runtime error or console line to the repo's anfra.log, as "service":"app", so
 * an agent reads it without a browser; or that this page mounted it, so the lines after it are of
 * the file as it is now. Fire and forget: a report that can't be sent is still in this page's
 * console and the panel.
 */
export function report (path: string, type: 'error', event: AppErrorEvent): void;
export function report (path: string, type: 'console', event: AppConsoleEvent): void;
export function report (path: string, type: 'mounted'): void;
export function report (path: string, type: 'error' | 'console' | 'mounted', event?: AppErrorEvent | AppConsoleEvent): void {
  fetch('/appserve/log', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    // Not keepalive: the page stays, and a browser caps keepalive bodies in flight at 64KB, so a
    // burst of failures would lose the reports over it.
    body: JSON.stringify(event ? { path, type, event } : { path, type }),
  }).catch(() => { /* the server is gone: nothing to tell */ });
}

/** Whether the server and its sidecars answer: core.status's state. */
export type Health = 'up' | 'down' | 'unreachable';

export async function health (): Promise<Health> {
  try {
    const { data } = await api.POST('/core.status', { body: {} });
    if (!data) return 'unreachable';
    return data.server.state === 'healthy' ? 'up' : 'down';
  } catch {
    return 'unreachable';
  }
}

/** The anfra serving, and a newer release when the server knows of one (core.version, from its check). */
export interface Version { current: string, latest?: string }

/** The version serving, with latest only when it is newer; none when the server can't be asked. */
export async function version (): Promise<Version | undefined> {
  try {
    const { data } = await api.POST('/core.version', { body: {} });
    if (!data) return undefined;
    return data.update?.available ? { current: data.version, latest: data.update.latest } : { current: data.version };
  } catch {
    return undefined;
  }
}

export type ChangeKind = 'breaking' | 'new' | 'improved' | 'fixed' | 'security' | 'other';

/** One change a release made: its text keeps the changelog's inline code and links, as markdown. */
export interface ReleaseChange { kind: ChangeKind, scope?: string, text: string }

/**
 * One of anfra's releases, with its notes: `date` is the day of its code, as 2026-12-02. `new` when
 * the last update brought it, read or not; `running` for the release a reader with nothing new is
 * shown, the one running or the one a build from source comes after.
 */
export interface Release {
  version: string, date?: string, url: string, changes: ReleaseChange[], new: boolean, running: boolean,
}

/** anfra's releases, newest first, up to the one running; GitHub, through the server. */
export const releases = () => json<Release[]>('/appserve/releases');

/**
 * What the page shows before the notes open, without GitHub: a newer release the server's check
 * found, and the update that brought the version running, while its notes are unread.
 */
export interface ReleaseStatus {
  running: string;
  latest?: { version: string, url: string };
  changelogUrl: string;
  updated?: { from: string, to: string };
}

export const releaseStatus = () => json<ReleaseStatus>('/appserve/releases/status');

/** Marks the notes read through a version, and answers the status that leaves. */
export async function markRead (version: string): Promise<ReleaseStatus> {
  const response = await fetch('/appserve/releases/mark-read', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ version }),
  });
  if (!response.ok) throw new Error(`The server answered ${response.status}.`);
  return response.json() as Promise<ReleaseStatus>;
}

/** A step of an update run from this page; `progress` is the download's share, 0 to 1. */
export interface UpdateEvent {
  phase: 'starting' | 'downloading' | 'checking' | 'restarting' | 'failed';
  progress?: number;
  error?: { code: string, message: string };
}

/**
 * Updates anfra to version, telling each step as the server sends it. The stream ends with
 * `restarting`, as the server starts again on the new anfra, or with `failed`; a refusal before it
 * starts, or a stream cut short, is a failure too.
 */
export async function runUpdate (version: string, onEvent: (event: UpdateEvent) => void): Promise<void> {
  const response = await fetch('/appserve/update', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ version }),
  });
  if (!response.ok || !response.body) {
    const body = await response.json().catch(() => undefined) as { error?: UpdateEvent['error'] } | undefined;
    onEvent({ phase: 'failed', error: body?.error });
    return;
  }
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
  let buffer = '';
  for (;;) {
    const { value, done } = await reader.read();
    if (done) return;
    buffer += value;
    for (let end = buffer.indexOf('\n\n'); end >= 0; end = buffer.indexOf('\n\n')) {
      const data = buffer.slice(0, end).split('\n').filter((l) => l.startsWith('data: ')).map((l) => l.slice(6)).join('\n');
      buffer = buffer.slice(end + 2);
      if (data) onEvent(JSON.parse(data) as UpdateEvent);
    }
  }
}

/** One AML problem, as the problems banner shows it. */
export interface AmlProblem { file?: string, line?: number, column?: number, message: string }

/**
 * The repo's AML problems: the files that do not compile, and the validator suite's error
 * findings. Warnings are left out of the banner.
 */
export async function problems (): Promise<AmlProblem[]> {
  const { data } = await api.POST('/core.validate', { body: {} });
  if (!data) return [];
  return [
    ...(data.diagnostics ?? []).map((d) => ({ file: d.filePath, line: d.row, column: d.col, message: d.message })),
    ...(data.reports ?? []).filter((r) => r.severity === 'error').map((r) => ({ file: r.filePath, message: r.message })),
  ];
}

/** What changed in the repo, while live reload is on. */
export type RepoEvent = { type: 'apps', paths: string[] } | { type: 'aml' };
