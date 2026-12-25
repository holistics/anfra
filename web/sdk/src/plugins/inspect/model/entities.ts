/**
 * A query's or a control's key, as the panels keep what they show of one (`query:<app>/<name>`,
 * `control:<app>/<name>`), and whether the app still has it.
 */
import { findApp } from '../../../common/names';
import type { InspectedApp } from '../../../common/types';

type Kind = 'query' | 'control';

/** Whether the app named `app` has a query, or a control, by this name. */
export function hasEntity (apps: readonly InspectedApp[], kind: Kind, app: string, name: string): boolean {
  const found = findApp(apps, app);
  return Object.hasOwn((kind === 'query' ? found?.queries : found?.controls) ?? {}, name);
}

const ENTITY_KEY = /^(query|control):([^/]*)\/(.+)$/;

/**
 * Whether `key` names a query or a control its app no longer has. False for a key that names
 * neither, which isn't an entity's to drop.
 */
export function entityGone (key: string | undefined, apps: readonly InspectedApp[]): boolean {
  const match = key ? ENTITY_KEY.exec(key) : null;
  if (!match) return false;
  return !hasEntity(apps, match[1] as Kind, match[2]!, match[3]!);
}
