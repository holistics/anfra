/**
 * The frame's snapshots: the state of the Data App in it, posted after each change while something
 * listens. One per mount, which the panel and the host's own page read alike.
 */
import type { InspectedApp, InspectedStructure, StructureNode } from '../common/types';
import type { MountContext } from './plugin';

/** What the frame says while something listens: every app's state, and the page's structure. No rows. */
export interface Snapshot {
  apps: InspectedApp[];
  structure: InspectedStructure;
}

export const isObject = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null && !Array.isArray(value);

/** A structure node, and every one under it, of the shape the tabs read. */
const isNodeTree = (value: unknown): boolean => isObject(value) && typeof value.key === 'string' && typeof value.kind === 'string'
  && Array.isArray(value.problems) && Array.isArray(value.children) && value.children.every(isNodeTree);

/**
 * A snapshot as the frame posts it, or undefined when it isn't one: the frame is the definition's
 * realm, so a listener gets only something of the snapshot's shape, never what a script made up.
 */
export function checkSnapshot (payload: unknown): Snapshot | undefined {
  if (!isObject(payload) || !Array.isArray(payload.apps) || !payload.apps.every(isObject)) return undefined;
  const structure = payload.structure ?? { nodes: [], usage: {} };
  if (!isObject(structure) || !Array.isArray(structure.nodes) || !structure.nodes.every(isNodeTree) || !isObject(structure.usage ?? {})) return undefined;
  return {
    apps: payload.apps as unknown as InspectedApp[],
    structure: { nodes: structure.nodes, usage: structure.usage ?? {} } as InspectedStructure,
  };
}

/** The runtime's side of a mount's snapshots. */
export interface Snapshots {
  /** Hear each snapshot, starting with one of the state now. Returns the function that stops listening. */
  listen: (listener: (snapshot: Snapshot) => void) => () => void;
  /** A frame's `anfra.snapshot`, unchecked. */
  receive: (payload: unknown) => void;
  /** The frame's document (re)loaded: tell it again to post them. */
  ready: () => void;
  dispose: () => void;
}

export function createSnapshots (mount: MountContext): Snapshots {
  const listeners = new Set<(snapshot: Snapshot) => void>();
  return {
    listen (listener) {
      listeners.add(listener);
      // The frame answers each watch with a snapshot, even when it is watched already.
      mount.emit('anfra.watch', true);
      return () => {
        if (listeners.delete(listener) && listeners.size === 0) mount.emit('anfra.watch', false);
      };
    },
    receive (payload) {
      if (listeners.size === 0) return;
      const checked = checkSnapshot(payload);
      if (!checked) return;
      listeners.forEach((listener) => {
        try { listener(checked); } catch { /* one listener must not stop the others */ }
      });
    },
    ready () {
      if (listeners.size > 0) mount.emit('anfra.watch', true);
    },
    dispose () {
      listeners.clear();
    },
  };
}
