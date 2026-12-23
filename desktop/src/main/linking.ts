// Links a chat to the Data App it makes. Only one chat works at a time, so a Data App that is new while it
// works is its own.
import { allApps, type CatalogEntry } from '@/lib/catalog';
import type { OpenChat } from '../bridge';

/**
 * The chat with the first Data App that is in `after` but not in `before`, if it has none yet. A chat whose Data
 * App is gone gets the new one too, because its agent renamed it.
 */
export function withNewDataApp (chat: OpenChat, before: CatalogEntry[], after: CatalogEntry[]): OpenChat {
  const now = allApps(after);
  if (now.some(({ path }) => path === chat.path)) return chat;
  const known = new Set(allApps(before).map(({ path }) => path));
  const made = now.find(({ path }) => !known.has(path));
  return made ? { ...chat, path: made.path } : chat;
}
