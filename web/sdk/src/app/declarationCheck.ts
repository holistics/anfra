/**
 * Warns a Data App's author of what their page creates that its declaration doesn't have. A server
 * holds users who don't have permission to query datasets to the declaration, so those queries and
 * controls fail for them while they work for the author.
 *
 * The declaration is the server's own reading, sent by the host (`anfra.declaration`). Without one,
 * nothing here runs.
 */
import type { FrameKernel } from './kernel';
import type { AppJson, DeclarationJson, MappingJson } from '../common/types';

/** How many names one warning lists. */
const NAMES_SHOWN = 10;

export interface Undeclared {
  /** Queries and controls the declaration doesn't have, then the mappings between those it has. */
  missing: string[];
  /** Queries it has with another dataset or AQL. */
  changed: string[];
}

const mappingKey = (m: MappingJson) => JSON.stringify(m.kind === 'control'
  ? [m.kind, m.from.name, m.to.name, m.field, m.aggregation ?? null]
  : [m.kind, m.from.name, m.to.name]);

function mappingLabel (m: MappingJson): string {
  return m.kind === 'control' ? `${m.from.name} → ${m.to.name} on ${m.field}` : `${m.from.name} → ${m.to.name}`;
}

/**
 * What `app` has beyond `declared`. Only what a server checks of a page's calls counts: a query's
 * page size or a control's label may differ.
 */
export function undeclaredIn (app: AppJson, declared: AppJson | undefined): Undeclared {
  const has = (entities: object | undefined, name: string) => !!entities && Object.hasOwn(entities, name);
  const missing: string[] = [];
  const changed: string[] = [];
  for (const [name, query] of Object.entries(app.queries)) {
    if (!has(declared?.queries, name)) missing.push(name);
    else if (query.dataset !== declared!.queries[name].dataset || query.aql !== declared!.queries[name].aql) changed.push(name);
  }
  for (const kind of ['filters', 'dateDrills'] as const) {
    missing.push(...Object.keys(app[kind]).filter((name) => !has(declared?.[kind], name)));
  }
  // A mapping of something missing is missing with it, and says nothing more.
  const gone = new Set(missing);
  const mapped = new Set(declared?.mappings.map(mappingKey));
  for (const mapping of app.mappings) {
    if (gone.has(mapping.from.name) || gone.has(mapping.to.name) || mapped.has(mappingKey(mapping))) continue;
    missing.push(mappingLabel(mapping));
  }
  return { missing, changed };
}

function listed (names: string[]): string {
  const shown = names.slice(0, NAMES_SHOWN).map((name) => `\`${name}\``).join(', ');
  return names.length > NAMES_SHOWN ? `${shown} and ${names.length - NAMES_SHOWN} more` : shown;
}

/** Start checking the frame's apps once the host sends the declaration; `kernel` is the kernel's own. */
export function installDeclarationCheck (kernel: FrameKernel): void {
  const win = kernel.window;
  let declaration: DeclarationJson | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  // Each name is warned of once, however often the page creates it again.
  const warned = new Set<string>();

  // The prefix isn't `anfra:`, which keeps a line from the host (reporting.ts).
  const warn = (message: string) => (win as Window & typeof globalThis).console?.warn(`[anfra-sdk] ${message}`);

  function check (): void {
    timer = undefined;
    if (!declaration) return;
    const missing: string[] = [];
    const changed: string[] = [];
    kernel.sdk.apps.forEach((app, index) => {
      const unwarned = (kind: string) => (name: string) => {
        const key = `${index} ${kind} ${name}`;
        if (warned.has(key)) return false;
        warned.add(key);
        return true;
      };
      const found = undeclaredIn(app.toJSON(), declaration!.apps[index]);
      missing.push(...found.missing.filter(unwarned('missing')));
      changed.push(...found.changed.filter(unwarned('changed')));
    });
    if (missing.length) {
      warn(`Users who don't have permission to query datasets can't use ${listed(missing)}, because the page doesn't create `
        + `${missing.length > 1 ? 'them' : 'it'} as it loads. Create every query, control and mapping as the page loads, `
        + 'not after a query result or a timer, and not only for some users.');
    }
    if (changed.length) {
      warn(`Users who don't have permission to query datasets can't run ${listed(changed)}, because the page changed `
        + `${changed.length > 1 ? 'their' : 'its'} dataset or AQL after it loaded. Create a query for each version as the page loads instead.`);
    }
  }

  /** Once the page has loaded: until then it may still be setting up what it declares. */
  function schedule (): void {
    if (declaration && win.document.readyState === 'complete' && timer === undefined) timer = setTimeout(check, 50);
  }

  kernel.on('declaration', (sent: DeclarationJson) => {
    const [problem] = sent.problems;
    if (problem) {
      // The server trusts nothing in a declaration with a problem, so there is nothing to compare with.
      warn('Users who don\'t have permission to query datasets can\'t run any of this Data App\'s queries, because reading what it '
        + `declares failed${problem.line ? ` at line ${problem.line}` : ''}: ${problem.message}`);
      return;
    }
    declaration = sent;
    schedule();
  });
  win.addEventListener('load', schedule);
  kernel.onApp((app) => {
    app.subscribe(schedule);
    schedule();
  });
}
