/**
 * The browser a definition expects, as far as declaring needs one: a `window` and `document` whose
 * lookups never come back null, events that fire only when the run fires them, and timers that never
 * do. Any name the page doesn't define, a missing CDN library's (`echarts`) among them, reads as
 * `anything()`, so code written against the DOM runs through without a DOM.
 */

type Listener = EventListenerOrEventListenerObject;

/** A value every lookup, call and `new` of which is another such value; `''` or `0` as a primitive. */
export function anything (): unknown {
  const values = new Map<PropertyKey, unknown>();
  const proxy: unknown = new Proxy(function () { /* callable and constructible */ }, {
    get (_, key) {
      if (key === Symbol.toPrimitive) return (hint: string) => (hint === 'number' ? 0 : '');
      if (key === Symbol.iterator) return function* () { /* empty */ };
      // Any other well-known symbol would make it something it isn't: `Symbol.match`, a RegExp.
      if (typeof key === 'symbol' || key === 'then') return undefined;
      if (key === 'length') return 0;
      if (key === 'toString' || key === 'valueOf') return () => '';
      if (!values.has(key)) values.set(key, anything());
      return values.get(key);
    },
    set (_, key, value, receiver) {
      // The global object's prototype is one: a sloppy-mode `x = 1` lands on the global, not here.
      if (receiver !== proxy) {
        Object.defineProperty(receiver, key, { value, writable: true, enumerable: true, configurable: true });
      } else {
        values.set(key, value);
      }
      return true;
    },
    has: () => true,
    apply: () => anything(),
    construct: () => anything() as object,
  });
  return proxy;
}

class Listeners {
  private readonly byType = new Map<string, Listener[]>();

  add (type: string, listener: Listener | null): void {
    if (!listener) return;
    const list = this.byType.get(type) ?? [];
    if (!list.includes(listener)) list.push(listener);
    this.byType.set(type, list);
  }

  remove (type: string, listener: Listener | null): void {
    const list = this.byType.get(type);
    if (list && listener) this.byType.set(type, list.filter((l) => l !== listener));
  }

  get (type: string): Listener[] {
    return [...(this.byType.get(type) ?? [])];
  }
}

function eventTarget (listeners: Listeners) {
  return {
    addEventListener: (type: string, listener: Listener | null) => listeners.add(type, listener),
    removeEventListener: (type: string, listener: Listener | null) => listeners.remove(type, listener),
    dispatchEvent: () => true,
  };
}

class StubAbortSignal {
  aborted = false;

  reason: unknown = undefined;

  onabort: ((event: unknown) => void) | null = null;

  private readonly listeners = new Listeners();

  addEventListener (type: string, listener: Listener | null): void { this.listeners.add(type, listener); }

  removeEventListener (type: string, listener: Listener | null): void { this.listeners.remove(type, listener); }

  throwIfAborted (): void {
    if (this.aborted) throw this.reason;
  }

  abort (reason: unknown): void {
    if (this.aborted) return;
    this.aborted = true;
    this.reason = reason ?? new Error('This operation was aborted');
    const event = { type: 'abort', target: this };
    this.onabort?.(event);
    this.listeners.get('abort').forEach((l) => (typeof l === 'function' ? l(event as never) : l.handleEvent(event as never)));
  }
}

class StubAbortController {
  readonly signal = new StubAbortSignal();

  abort (reason?: unknown): void { this.signal.abort(reason); }
}

const intl = {
  NumberFormat: class {
    format (value: unknown): string { return String(value); }

    resolvedOptions () { return { locale: 'en-US' }; }
  },
  DateTimeFormat: class {
    format (value: unknown): string { return new Date(value as number).toISOString(); }

    resolvedOptions () { return { locale: 'en-US', timeZone: 'UTC' }; }
  },
};

/** The page's lifecycle, as the run drives it. */
export interface Page {
  /** Fires `DOMContentLoaded`, then `load`, as a browser does once the page's scripts have run. */
  fire (type: 'DOMContentLoaded' | 'load'): void;
  /** Puts an app declaration's script in the document, with its text. */
  addAppDeclaration (text: string): void;
}

/**
 * Makes `global` the page a definition runs in. `report` hears what throws where no script can
 * catch it: an event listener, a microtask. Call `unknownGlobals` after the last of the run's own
 * code is installed, since it changes what every unknown name reads as.
 */
export function installPage (global: Record<string, unknown>, report: (error: unknown) => void): Page & { unknownGlobals (): void } {
  const windowListeners = new Listeners();
  const documentListeners = new Listeners();
  const appDeclarations: unknown[] = [];
  const documentOwn: Record<PropertyKey, unknown> = {
    // The scripts Anfra.loadApp() looks through. No other element is here to find.
    querySelectorAll: (selector: string) => (selector === 'script' ? [...appDeclarations] : anything()),
    readyState: 'loading',
    defaultView: global,
    // Real promises, since a stand-in has no `then`: pages draw again once their fonts are ready.
    fonts: Object.assign(anything() as object, { ready: Promise.resolve(), load: async () => [] }),
    ...eventTarget(documentListeners),
  };
  const document = new Proxy(documentOwn, {
    get: (target, key) => (key in target ? target[key] : (target[key] = anything())),
  });

  let timer = 0;
  const later = () => ++timer;
  const ignore = () => undefined;
  const noop = new Proxy({}, { get: () => ignore });

  Object.assign(global, {
    window: global,
    self: global,
    globalThis: global,
    document,
    ...eventTarget(windowListeners),
    console: noop,
    setTimeout: later,
    setInterval: later,
    requestAnimationFrame: later,
    requestIdleCallback: later,
    clearTimeout: ignore,
    clearInterval: ignore,
    cancelAnimationFrame: ignore,
    cancelIdleCallback: ignore,
    queueMicrotask: (callback: () => void) => {
      void Promise.resolve().then(() => {
        try { callback(); } catch (err) { report(err); }
      });
    },
    matchMedia: (media: string) => ({
      matches: false, media, onchange: null, addEventListener: ignore, removeEventListener: ignore, addListener: ignore, removeListener: ignore,
    }),
    AbortController: StubAbortController,
    AbortSignal: StubAbortSignal,
  });
  if (typeof global.Intl === 'undefined') global.Intl = intl;

  const call = (listener: Listener | null | undefined, event: unknown) => {
    try {
      if (typeof listener === 'function') listener.call(global, event as Event);
      else listener?.handleEvent(event as Event);
    } catch (err) {
      report(err);
    }
  };

  return {
    addAppDeclaration (text) {
      appDeclarations.push({ textContent: text, getAttribute: (name: string) => (name === 'type' ? 'application/anfra-app' : null) });
    },
    fire (type) {
      documentOwn.readyState = type === 'DOMContentLoaded' ? 'interactive' : 'complete';
      if (type === 'DOMContentLoaded') {
        const event = { type, target: document, bubbles: true, preventDefault: ignore, stopPropagation: ignore };
        documentListeners.get(type).forEach((l) => call(l, event));
        windowListeners.get(type).forEach((l) => call(l, event));
      } else {
        const event = { type, target: global, bubbles: false, preventDefault: ignore, stopPropagation: ignore };
        windowListeners.get(type).forEach((l) => call(l, event));
        if (typeof global.onload === 'function') call(global.onload as Listener, event);
      }
    },
    unknownGlobals () {
      Object.setPrototypeOf(global, anything() as object);
    },
  };
}
