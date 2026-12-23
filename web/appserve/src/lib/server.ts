// What the appserve frontend asks its server: the appserve backend's routes (/appserve/…), and the
// core API (/api) through the Anfra SDK's client, as any client of anfra does.
import { coreClient, loadDatasets } from '@holistics/anfra-sdk/api';
import type {
  AppConsoleEvent, AppErrorEvent, DatasetDescriptor, User,
} from '@holistics/anfra-sdk/common';
import type { CatalogEntry } from './catalog';

/** The core API for the Data Apps: their queries count as use of anfra, in its usage stats. */
export const api = coreClient('/api');

/** The core API for the page's own calls, which no one chose to run: marked, so the server doesn't record them. */
const pageApi = coreClient('/api', (input, init) => {
  const request = new Request(input, init);
  request.headers.set('X-Anfra-No-Usage-Stats', '1');
  return fetch(request);
});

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
}

async function json<T> (path: string): Promise<T> {
  const response = await fetch(path);
  if (!response.ok) throw new Error(`The server answered ${response.status}.`);
  return response.json() as Promise<T>;
}

export const context = () => json<Context>('/appserve/context');
export const catalog = () => json<CatalogEntry[]>('/appserve/apps');
/** What the Data App at `path` is provisioned with: the datasets it lists. */
export async function datasets (path: string): Promise<Record<string, DatasetDescriptor>> {
  return (await loadDatasets(pageApi, undefined, { dataApp: { id: dataAppId(path) } })).datasets;
}

/**
 * The problems of the repo's datasets that couldn't be loaded, or that are incomplete, such as a
 * data source the repo doesn't configure. The files that do not compile are left to `problems`.
 */
export async function datasetProblems (): Promise<AmlProblem[]> {
  const loaded = await loadDatasets(pageApi);
  return loaded.diagnostics.filter((d) => !d.filePath).map((d) => ({ message: d.message }));
}

/** A Data App's id: its path in the repo. `path` is under apps/. */
export const dataAppId = (path: string) => `apps/${path}`;

const encoded = (path: string) => path.split('/').map(encodeURIComponent).join('/');

/** A Data App definition, as written. */
export async function definition (path: string): Promise<string> {
  const response = await fetch(`/appserve/files/${encoded(path)}`);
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

/**
 * Tell the server that someone opened a Data App, for its usage stats. It isn't told which one. Fire
 * and forget.
 */
export function opened (): void {
  fetch('/appserve/opened', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' })
    .catch(() => { /* the server is gone: nothing to tell */ });
}

/** Whether the server and its sidecars answer: core.status's state. */
export type Health = 'up' | 'down' | 'unreachable';

export async function health (): Promise<Health> {
  try {
    const { data } = await pageApi.POST('/core.status', { body: {} });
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
    const { data } = await pageApi.POST('/core.version', { body: {} });
    if (!data) return undefined;
    return data.update?.available ? { current: data.version, latest: data.update.latest } : { current: data.version };
  } catch {
    return undefined;
  }
}

/** One AML problem, as the problems banner shows it. */
export interface AmlProblem { file?: string, line?: number, column?: number, message: string }

/**
 * The repo's AML problems: the files that do not compile, and the validator suite's error
 * findings. Warnings are left out of the banner.
 */
export async function problems (): Promise<AmlProblem[]> {
  const { data } = await pageApi.POST('/core.validate', { body: {} });
  if (!data) return [];
  return [
    ...(data.diagnostics ?? []).map((d) => ({ file: d.filePath, line: d.row, column: d.col, message: d.message })),
    ...(data.reports ?? []).filter((r) => r.severity === 'error').map((r) => ({ file: r.filePath, message: r.message })),
  ];
}

/** What changed in the repo, while live reload is on. */
export type RepoEvent = { type: 'apps', paths: string[] } | { type: 'aml' };
