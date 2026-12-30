import type { QueryStamp, ResolvedDatasetDescriptor, User } from '../common/types';
import type { CommandContribution, TabContribution } from './contributions';

/**
 * What a plugin is, the host's side: a name, a version, the plugins it needs, a host half that
 * answers its calls, and the frame half's code. See docs/designs/sdk-plugins.md.
 */

/** Who made a call. Middleware and handlers can tell the definition's calls from a plugin's. */
export type Caller =
  /** The Data App's frame: its definition, or a plugin's frame half there. */
  | { kind: 'frame' }
  /** The host page's own code, through `Host.call` or `MountedDataApp.call`. */
  | { kind: 'host' }
  /** Another plugin's host half, by its name. */
  | { kind: 'plugin', plugin: string };

export interface CallOptions {
  signal?: AbortSignal;
}

/** One call, as its handler and each middleware see it. */
export interface CallContext {
  /** The call's full name, `<plugin>.<name>`. */
  readonly name: string;
  readonly caller: Caller;
  /**
   * Who led to this call, outermost first, ending with `caller`: a query an agent plugin runs for
   * the frame's prompt is `[frame, plugin agent]`. Decide by it, or by `origin`, what a call started
   * by the frame may do, since a plugin's call made for the frame has the plugin as its `caller`.
   */
  readonly chain: readonly Caller[];
  /** Who started the chain: the frame, or the host (`chain[0]`). */
  readonly origin: Caller;
  /** Aborts when the caller cancels. */
  readonly signal: AbortSignal;
  /** The frame the call is about: the one that made it, or the one the host named. */
  readonly mount?: MountContext;
  /** The middleware the call has passed through so far, by name, outermost first. */
  readonly trace: readonly string[];
  /**
   * The query the frame says the call is for: a query's run or page, or its export. The frame's
   * word, checked only for its shape: show a call under it, never decide by it.
   */
  readonly stamp?: QueryStamp;
  /** Whether a plugin made it as an exploratory query (`HandlerCallOptions.exploratory`). */
  readonly exploratory?: boolean;
}

export interface HandlerCallOptions extends CallOptions {
  /**
   * Hold the call to what this chain's origin may call: started by the frame, it is refused unless
   * the frame could make it itself. For a handler that forwards a call, or a request, the frame
   * chose, so the plugin can't be made to make a host-only call for it.
   */
  asOrigin?: boolean;
  /**
   * For a query (`core.submitQuery`, `export.query`) that the plugin makes for the reader and the
   * app doesn't declare, such as the rows behind a chart's point. The server doesn't hold it to the
   * queries the app declares, but refuses it when the app doesn't allow such queries. The call
   * carries this one's stamp, so the server knows which app it was opened from. The frame can't ask
   * for it: only a host half can.
   */
  exploratory?: boolean;
}

/** What a plugin's handler gets: the call, and a way to make calls of its own as that plugin. */
export interface HandlerContext extends CallContext {
  /**
   * Make another plugin's call, through the same pipeline, as this plugin, about the same frame. It
   * carries this call's chain, with this plugin added.
   */
  call: <T = unknown>(name: string, request?: unknown, options?: HandlerCallOptions) => Promise<T>;
}

export type CallHandler = (request: any, context: HandlerContext) => unknown; // eslint-disable-line @typescript-eslint/no-explicit-any

export interface CallDefinition {
  handler: CallHandler;
  /** Whether a frame may make this call. Off unless true: a call is the host's until its plugin says. */
  frame?: boolean;
}

/**
 * Code around calls, chosen by name: `*`, `<plugin>.*`, or one call's full name. It may change the
 * request, answer in place of the plugin (not calling `next`), refuse the call (throwing), or change
 * the answer. Every call passes through it, whoever made it. A plugin's middleware is as powerful as
 * the host's: it sees and may change every call on the page, not only its plugin's.
 */
export interface Middleware {
  /** Names the middleware in a call's trace, and orders it among middleware of the same stage. */
  name: string;
  match: string | readonly string[];
  /** Lower runs first (outermost). 0 unless given. Ties are ordered by name, never by registration. */
  stage?: number;
  handle: (request: unknown, context: CallContext, next: (request?: unknown) => Promise<unknown>) => unknown;
}

/** One mounted frame, as a plugin's host half sees it. */
export interface MountContext {
  readonly id: number;
  readonly frame: HTMLIFrameElement;
  /** The host page's document, where the frame is. */
  readonly document: Document;
  /** Who reads the Data App, and the datasets it may query: what the frame is provisioned with. */
  readonly user: User;
  readonly datasets: Readonly<Record<string, ResolvedDatasetDescriptor>>;
  /** Make a call a frame half answers, in this frame. */
  call: <T = unknown>(name: string, request?: unknown, options?: CallOptions) => Promise<T>;
  /** Send this frame an event. */
  emit: (name: string, payload?: unknown) => void;
  /** Listen to this frame's events, by full name. Returns the function that stops listening. */
  on: (name: string, listener: (payload: any) => void) => () => void; // eslint-disable-line @typescript-eslint/no-explicit-any
  /** Each time the frame's document (re)loads and its kernel runs. */
  onReady: (listener: () => void) => () => void;
  /** Tell the host its commands' state changed for this frame, so it reads each `state` again. */
  commandsChanged: () => void;
}

/**
 * Checks one of a frame's events before the host hears it: what it returns is what listeners get,
 * and `undefined` drops the event. A frame's events are as untrusted as its calls.
 */
export type EventCheck = (payload: unknown, mount: MountContext) => unknown;

export interface HostHalf {
  /** The calls this plugin answers, by their name under the plugin (`submitQuery`, not `core.submitQuery`). */
  calls?: Record<string, CallHandler | CallDefinition>;
  /**
   * The events a frame may send under this plugin's name (`snapshot`, not `inspect.snapshot`), each
   * with its check. An event no installed plugin declares never reaches the host.
   */
  events?: Record<string, EventCheck>;
  /** Middleware this plugin puts around calls, its own or others'. */
  middleware?: readonly Middleware[];
  /** Each time a frame is mounted. What it returns runs when the frame is unmounted. */
  mount?: (mount: MountContext) => void | (() => void);
  /** Commands for the host's action bar and command palette, ids under the plugin's name. */
  commands?: readonly CommandContribution[];
  /** Tabs for the mount's panel, ids under the plugin's name. */
  tabs?: readonly TabContribution[];
}

/** A frame half: code the host provisions into the frame, as script source (docs/designs/sdk-plugins.md). */
export interface FrameHalf {
  /** Runs before the definition, once per document: registers the plugin's API. */
  setup: string;
  /** Loaded on first use, through the kernel. */
  body?: string;
}

export interface Plugin {
  /** Lowercase letters, digits and dashes, starting with a letter. Names its calls, events and API. */
  name: string;
  version: string;
  /** Plugins this one needs; installing it without them fails. */
  requires?: readonly string[];
  host?: HostHalf;
  frame?: FrameHalf;
}

const NAME = /^[a-z][a-z0-9-]*$/;

/** Names reserved for the kernel: its own calls and commands (`panel.pick`), and members of `Anfra` and its entities. */
export const RESERVED_NAMES: ReadonlySet<string> = new Set(['anfra', 'panel', 'plugins', 'theme']);

const MEMBER = /^[A-Za-z][A-Za-z0-9]*$/;

/**
 * Check a plugin's names, which name its calls, events and API, and end up in the frame's script:
 * its own, and its calls' and events'. Throws on the first that is wrong.
 */
export function checkPlugin (plugin: Plugin): void {
  if (typeof plugin?.name !== 'string' || !NAME.test(plugin.name)) {
    throw new Error(`A plugin's name is lowercase letters, digits and dashes, starting with a letter: '${String(plugin?.name)}' is not.`);
  }
  if (RESERVED_NAMES.has(plugin.name)) throw new Error(`'${plugin.name}' is reserved for the SDK: name the plugin something else.`);
  for (const [kind, names] of [['call', Object.keys(plugin.host?.calls ?? {})], ['event', Object.keys(plugin.host?.events ?? {})]] as const) {
    for (const name of names) {
      if (!MEMBER.test(name)) throw new Error(`Plugin '${plugin.name}': '${name}' is not ${kind === 'call' ? 'a call' : 'an event'} name (letters and digits).`);
    }
  }
}

/** A plugin, checked (`checkPlugin`). A host checks every plugin it installs anyway. */
export function definePlugin<P extends Plugin> (plugin: P): P {
  checkPlugin(plugin);
  return plugin;
}
