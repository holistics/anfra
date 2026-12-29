/**
 * The kernel, as a plugin's frame half sees it: the app model, the bridge under the plugin's name,
 * a place in the plugin layer, and the ways to add API for the author. One per plugin, made by the
 * bootstrap before the definition runs (docs/designs/sdk-plugins.md).
 */
import {
  DataAppError, ValidationError, callFailed, connectionFailed, forbidden, fromHttpStatus, hasErrorCode, invalidRequest, isDataAppError,
} from '../common/errors';
import type { Endpoint } from '../common/endpoint';
import type {
  AnnotationInput, CallStamp, QueryRequest, QueryResult, QueryStamp, Slot,
} from '../common/types';
import { checkAnnotations } from './annotations';
import type { App } from './app';
import type { Control } from './controls';
import type { Query } from './query';
import type { Sdk } from './sdk';
import { declaredSlots, filledSlots } from './slots';
import { buildStructure, type BuiltStructure } from './structure';
import { layerRoot } from './layer';
import { overlayFor, type Overlay } from './overlay';
import { addExtension } from './extensions';
import { namedCall, snakeCase } from '../common/runtimeErrors';
import type { ContentUi, FrameMenuItem, ModalInput, Opened, PopoverInput } from './menu';
import { findApp } from '../common/names';

/** The kernel's own call: a plugin's frame body (answered by the host runtime). */
export const BODY_CALL = 'anfra.body';

/** Where a frame body leaves what it exports, for the moment it takes to read it. */
const BODY_GLOBAL = '__anfraBodyExports';

export const KERNEL_ERRORS = {
  DataAppError, ValidationError, invalidRequest, forbidden, connectionFailed, callFailed, fromHttpStatus, hasErrorCode, isDataAppError,
} as const;

export interface FrameKernel {
  /** The plugin's name: what its calls, events and API are named under. */
  readonly plugin: string;
  readonly window: Window;
  /** The SDK instance the definition gets as `Anfra`: its apps, datasets and user. */
  readonly sdk: Sdk;
  /** The SDK's errors and the helpers that make them: reject with these, in the API's shape. */
  readonly errors: typeof KERNEL_ERRORS;
  /** The overlay every part of the SDK shows nodes with. */
  readonly overlay: Overlay;
  /** The page's structure as it is now. */
  structure: () => BuiltStructure;
  /**
   * What a query runs with now, from its applied state: its dataset, its AQL, what reaches it
   * (mapped controls, the selection, the reader's sort, date drills) and the timezone, as its own
   * run and export are built. While a rerun is in flight, that is the rerun's request, not the one
   * behind the result on screen. For a plugin that runs a variant of the query: it changes what it
   * needs and sends it as `core.submitQuery`, through the pipeline like any query.
   */
  queryRequest: (query: Query) => QueryRequest;
  /**
   * What each column of a query does in the chart that draws it, as its elements declare it now
   * (`data-anfra-slots`), with the columns each slot holds in the current result. Undefined when they
   * declare none, or not the same ones: a plugin then does without.
   */
  slots: (query: Query) => readonly Slot[] | undefined;
  /**
   * Make a host half's call, by its full name (`core.submitQuery`). `stamp` names the query the call
   * is for, so the host shows it under that query (its request log). The kernel adds the query's id.
   */
  call: <T = unknown>(name: string, request?: unknown, signal?: AbortSignal, stamp?: CallStamp) => Promise<T>;
  /** Send the host one of this plugin's events, by its name under the plugin. */
  emit: (name: string, payload?: unknown) => void;
  /** Answer one of this plugin's calls made by the host, by its name under the plugin. */
  handle: (name: string, handler: (request: any, signal: AbortSignal) => unknown) => void; // eslint-disable-line @typescript-eslint/no-explicit-any
  /** Listen to one of this plugin's events from the host, by its name under the plugin. */
  on: (name: string, listener: (payload: any) => void) => void; // eslint-disable-line @typescript-eslint/no-explicit-any
  /** Each app the definition creates, and each already created. */
  onApp: (listener: (app: App) => void) => void;
  /** `Anfra.<plugin>`. */
  provide: (api: unknown) => void;
  /** `query.<plugin>` on every query, made once per query. */
  provideOnQuery: (factory: (query: Query) => unknown) => void;
  /** `control.<plugin>` on every control, made once per control. */
  provideOnControl: (factory: (control: Control) => unknown) => void;
  /** This plugin's shadow root in the plugin layer. */
  layer: () => ShadowRoot;
  /** The plugin's frame body, fetched and run on first use: what it exports. */
  body: <T = unknown>() => Promise<T>;
  /**
   * Add an entry to the menu on a marked block (`target: 'node'`) or on a query's rows
   * (`target: 'rows'`, opened by the definition's `query.menu`). The menu shows only once an entry
   * exists, from a plugin or the host.
   */
  menuItem: (item: FrameMenuItem) => void;
  /** Open a modal over the page, drawn by the kernel; your content goes in its own shadow root. */
  modal: (input: ModalInput) => Promise<Opened>;
  /** Open a popover beside a node or a point, following it as the page scrolls. */
  popover: (input: PopoverInput) => Promise<Opened>;
  /**
   * Set this plugin's annotations on a query, replacing its last set; `[]` clears it. `result` is
   * the `query.result` they were computed from: when it is no longer the query's, nothing changes
   * and this returns false. Throws on a malformed annotation; a rows anchor's row the result lacks
   * is dropped quietly. They go when the query's result is replaced, or at once when the
   * definition updates the query, so annotate each new result (`query.subscribe`).
   */
  annotate: (query: Query, annotations: readonly AnnotationInput[], options: { result: QueryResult }) => boolean;
}

/** What every plugin's kernel shares: the frame, the SDK, and the bridge's two directions. */
export interface KernelShared {
  window: Window;
  sdk: Sdk;
  endpoint: Endpoint;
  /** Calls the host makes into the frame, by full name. */
  handlers: Map<string, (request: unknown, signal: AbortSignal) => unknown>;
  /** Events the host sends, by full name. */
  listeners: Map<string, Set<(payload: unknown) => void>>;
  /** Listeners for each app created. */
  appListeners: Set<(app: App) => void>;
  /** The menu, the modal and the popover; set by the bootstrap once the kernel's own part is made. */
  contentUi?: ContentUi;
}

/** Run a frame body's code and take what it exports (it assigns `__anfraBody`). */
function runBody (win: Window, code: string): unknown {
  const target = win as unknown as Record<string, unknown>;
  const script = win.document.createElement('script');
  script.textContent = `(function () { var __anfraBody;\n${code}\n;self[${JSON.stringify(BODY_GLOBAL)}] = __anfraBody; })();`;
  (win.document.head ?? win.document.documentElement).appendChild(script);
  script.remove();
  const exported = target[BODY_GLOBAL] as { default?: unknown } | undefined;
  delete target[BODY_GLOBAL];
  if (!exported) throw new ValidationError('The host sent a plugin body that did not run.');
  return exported.default ?? exported;
}

/**
 * A plugin's member, its calls named as the app makes them, for a rejection the app leaves
 * unhandled: `Anfra.lineage()` is `call.lineage`, `Anfra.foo.bar()` `call.foo_bar`. Anything else
 * it passes on as it is.
 */
function namedMember (member: unknown, api: string): unknown {
  if (typeof member === 'function') return namedCall(member as (...args: never[]) => unknown, api);
  if (typeof member !== 'object' || member === null) return member;
  // Made once per method, so `Anfra.foo.bar === Anfra.foo.bar`.
  const named = new Map<string, { of: unknown, fn: unknown }>();
  return new Proxy(member, {
    get (target, key, receiver) {
      const value: unknown = Reflect.get(target, key, receiver);
      if (typeof value !== 'function' || typeof key !== 'string') return value;
      const made = named.get(key);
      if (made?.of === value) return made.fn;
      const fn = namedCall((value as (...args: never[]) => unknown).bind(target), `${api}_${snakeCase(key)}`);
      named.set(key, { of: value, fn });
      return fn;
    },
  });
}

/**
 * A plugin's stamp as it is sent: with the id of the query by that name in that app now, so the host
 * doesn't show the call under an earlier query of the name. A plugin never handles the id.
 */
function withQueryId (sdk: Sdk, { app, query, variant }: CallStamp): QueryStamp {
  const queries = findApp(sdk.apps, app)?.queries ?? {};
  const id = Object.hasOwn(queries, query) ? queries[query]?.id : undefined;
  return {
    app, query, ...(id !== undefined && { id }), ...(variant !== undefined && { variant }),
  };
}

export function createKernel (plugin: string, shared: KernelShared, entities: { Query: { prototype: Query }, Control: { prototype: Control } }): FrameKernel {
  const { window: win, sdk, endpoint } = shared;
  let loading: Promise<unknown> | undefined;
  return {
    plugin,
    window: win,
    sdk,
    errors: KERNEL_ERRORS,
    // Made on first use: a frame nobody inspects or locates in draws no layer at all.
    get overlay () {
      return overlayFor(win.document);
    },
    structure: () => buildStructure(win.document, sdk.apps),
    queryRequest (query) {
      const app = sdk.apps.find((candidate) => candidate.queries[query?.name] === query);
      if (!app) throw new ValidationError(`Query '${String(query?.name)}' belongs to no app.`, query?.name);
      return app.requestFor(query);
    },
    slots (query) {
      const app = sdk.apps.find((candidate) => candidate.queries[query?.name] === query);
      const slots = app && declaredSlots(win.document, app.name, query.name);
      return slots && filledSlots(slots, query);
    },
    call: (name, request, signal, stamp) => endpoint.call(name, request ?? null, signal, stamp && withQueryId(sdk, stamp)),
    emit: (name, payload) => endpoint.emit(`${plugin}.${name}`, payload ?? null),
    handle (name, handler) {
      shared.handlers.set(`${plugin}.${name}`, handler);
    },
    on (name, listener) {
      const full = `${plugin}.${name}`;
      if (!shared.listeners.has(full)) shared.listeners.set(full, new Set());
      shared.listeners.get(full)!.add(listener);
    },
    onApp (listener) {
      shared.appListeners.add(listener);
      sdk.apps.forEach((app) => listener(app));
    },
    provide (api) {
      if (plugin in sdk) throw new ValidationError(`Plugin '${plugin}' can't add a member Anfra already has.`);
      Object.defineProperty(sdk, plugin, { value: namedMember(api, snakeCase(plugin)), enumerable: true });
    },
    provideOnQuery: (factory) => addExtension(sdk.extensions.query, entities.Query.prototype, 'query', plugin,
      (query: Query) => namedMember(factory(query), snakeCase(plugin))),
    provideOnControl: (factory) => addExtension(sdk.extensions.control, entities.Control.prototype, 'control', plugin,
      (control: Control) => namedMember(factory(control), snakeCase(plugin))),
    layer: () => layerRoot(win.document, plugin),
    menuItem: (item) => shared.contentUi?.addItem(plugin, item),
    modal: (input) => shared.contentUi!.modal(input),
    popover: (input) => shared.contentUi!.popover(input),
    annotate (query, annotations, options) {
      // A slow plugin may finish after the query went: its result is gone with it.
      if (query?.isRemoved) return false;
      const app = sdk.apps.find((candidate) => candidate.queries[query?.name] === query);
      if (!app) throw new ValidationError(`Plugin '${plugin}' annotated a query that belongs to no app.`, query?.name);
      if (!options || typeof options.result !== 'object' || options.result === null) {
        throw new ValidationError(`Plugin '${plugin}' annotated query '${query.name}' without the result it computed them from ({ result: query.result }).`, query.name);
      }
      if (!query.isCurrentResult(options.result)) return false;
      query.setAnnotations(plugin, checkAnnotations(plugin, query.name, options.result, annotations));
      return true;
    },
    body<T> () {
      loading ??= endpoint.call<string>(BODY_CALL, { plugin })
        .then((code) => runBody(win, code))
        .catch((err: unknown) => {
          loading = undefined;
          throw err;
        });
      return loading as Promise<T>;
    },
  };
}
