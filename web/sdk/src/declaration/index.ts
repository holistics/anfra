// What anfra evaluates, before a definition's scripts, to read the definition's declaration without
// a browser or a host (internal/appdeclaration, docs/designs/app-declaration.md). Built as one classic
// script that leaves these exports in `__anfraDeclaration`, shipped in the package as `declaration.js`.
import { createSdk, type Sdk } from '../app/sdk';
import { installSandbox } from '../app/sandbox';
import type { AppJson, Backend, DatasetDescriptor, User } from '../common/types';
import { installPage, type Page } from './stubs';
import { toDescriptor } from '../api/datasets';
import type { components } from '../api/schema';

/**
 * The version of the contract between this bundle and the Go side that runs it
 * (internal/appdeclaration): what `setup` takes (the show op's datasets), what `declare` takes (an
 * app declaration's text), what a definition's thrown error is handed to `thrown` as, `fire`'s
 * events, and the JSON `read` returns. The Go side refuses a bundle of another protocol. Bump it,
 * and the Go constant with it, whenever any of those changes.
 */
export const protocol = 2;

type ShowDataset = components['schemas']['ShowDataset'];

/** No one in particular: a definition that declares differently per reader is read as this one sees it. */
const NEUTRAL_READER: User = {
  id: 0,
  name: '',
  email: '',
  role: '',
  timezone: 'UTC',
  permissions: { canViewGeneratedSql: false, canExportData: false },
};

/** Runs nothing: a query's result never comes, and a field's suggestions are none. */
const IDLE: Backend = {
  submitQuery: () => new Promise(() => { /* never settles */ }),
  fieldSuggestions: async () => [],
};

/** A stack frame in a definition's script, which the run names `definition.html` (internal/appdeclaration). */
const DEFINITION_FRAME = /definition\.html:(\d+)/;

interface Problem {
  kind: 'script_error' | 'limit';
  message: string;
  line?: number;
}

let sdk: Sdk | undefined;
let page: Page | undefined;
const problems: Problem[] = [];

function messageOf (error: unknown): string {
  try {
    return String(error);
  } catch {
    return 'A value that cannot be printed was thrown.';
  }
}

/** The line in the definition that `error` was thrown from: its innermost frame in a definition script. */
function lineOf (error: unknown): number | undefined {
  const stack = (error as { stack?: unknown } | null)?.stack;
  if (typeof stack !== 'string') return undefined;
  const match = DEFINITION_FRAME.exec(stack);
  return match ? Number(match[1]) : undefined;
}

function report (error: unknown): void {
  const message = messageOf(error);
  if (message === 'InternalError: out of memory') {
    problems.push({ kind: 'limit', message: 'The definition used more memory than reading a declaration allows.' });
    return;
  }
  const line = lineOf(error);
  problems.push({ kind: 'script_error', message, ...(line ? { line } : {}) });
}

/**
 * Provisions `Anfra` with the neutral reader and `shown`, the repo's datasets as `core.show` answers
 * them, built as appserve builds them: each shown in full, with the SDK's own toDescriptor. Makes
 * the global a page.
 */
export function setup (shown: ShowDataset[]): void {
  const datasets: Record<string, DatasetDescriptor> = {};
  shown.filter((d) => d.models).forEach((d) => { datasets[d.fqn] = toDescriptor(d); });
  const global = globalThis as unknown as Record<string, unknown>;
  const installed = installPage(global, report);
  page = installed;
  sdk = createSdk({ datasets, user: NEUTRAL_READER, backend: IDLE });
  installSandbox(sdk, global);
  installed.unknownGlobals();
}

/** Adds an app declaration's script to the document, for the scripts that run after it to load. */
export function declare (text: string): void {
  page?.addAppDeclaration(text);
}

/** Records what a definition script threw. */
export function thrown (error: unknown): void {
  report(error);
}

/** Fires one of the page's load events. */
export function fire (type: 'DOMContentLoaded' | 'load'): void {
  page?.fire(type);
}

/** Every app's declaration so far, in creation order, and the problems so far, as JSON. */
export function read (): string {
  const apps: AppJson[] = (sdk?.apps ?? []).map((app) => app.toJSON());
  return JSON.stringify({ apps, problems });
}
