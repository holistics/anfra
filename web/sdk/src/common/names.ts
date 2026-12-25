/**
 * The names a Data App gives its parts: its apps, queries, filters and date
 * drills. They are ids, not labels, and markup refers to them (`data-anfra-query="builder/trend"`),
 * so all follow one rule. The server's reader of an app declaration has the same one
 * (shared/repoformat/appdeclaration.go).
 */
const NAME = /^[A-Za-z][A-Za-z0-9_-]{0,99}$/;

/** What a name has to be, for the error that refuses one. */
export const NAME_RULE = 'Start with a letter, then use only letters (a to z), digits, _ and -, up to 100 characters in all, such as revenue_by_month';

export const isName = (value: unknown): value is string => typeof value === 'string' && NAME.test(value);

/** Whether `value` can be an app's name: empty is that of the page's app without one. */
export const isAppName = (value: unknown): value is string => value === '' || isName(value);

/** The app by this name among a page's. */
export function findApp<T extends { readonly name: string }> (apps: readonly T[], name: string): T | undefined {
  return apps.find((app) => app.name === name);
}
