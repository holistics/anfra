// What's wrong with a Data App's list of the datasets it uses (`<meta name="anfra-datasets">`), as
// the banner over the app says it: a host lets the app query only the datasets it lists, so a
// wrong list fails its queries.
import { suggest } from '@holistics/anfra-sdk/common';

/** A piece of a banner line: text, or code the reader writes, as the code it is. */
export type Segment = string | { code: string };

/** A banner: what fails and why, then how to fix it, and what to ask an agent, when it can. */
export interface ListProblem {
  cause: Segment[];
  fix: Segment[];
  agentHint?: string;
}

const META = '<meta name="anfra-datasets">';

/** `a`, `a and b`, `a, b and c`. */
function joinAll (items: string[]): string {
  return items.length < 2 ? items.join('') : `${items.slice(0, -1).join(', ')} and ${items[items.length - 1]}`;
}

const quote = (name: string) => JSON.stringify(name);

/**
 * The problem with the datasets a Data App lists, or undefined when there's none. `listed` is what it
 * lists, undefined when it has no list at all; `known` is the repo's datasets, undefined when they
 * can't be told, and then a listed name isn't checked.
 */
export function listProblem (listed: string[] | undefined, known: string[] | undefined): ListProblem | undefined {
  if (!listed) {
    return {
      cause: ["This app doesn't list the datasets it uses, so all its queries fail."],
      fix: ["List each one's full name in its ", { code: '<head>' }, ': ', { code: '<meta name="anfra-datasets" content="…">' }],
      agentHint: 'You may ask your agent to "Fix missing anfra-datasets in data apps".',
    };
  }
  if (!known) return undefined;
  const unknown = listed.filter((name) => !known.includes(name));
  if (!unknown.length) return undefined;

  const one = unknown.length === 1;
  const cause = [`This app lists ${joinAll(unknown.map(quote))}, which ${one ? "isn't a dataset" : "aren't datasets"} in this repo, `
    + `so queries on ${one ? 'it' : 'them'} fail.`];
  const meant = unknown.flatMap((name) => {
    const match = suggest(name, known);
    return match ? [{ name, match }] : [];
  });
  if (!meant.length) {
    return { cause, fix: [`Fix the ${one ? 'name' : 'names'}, or remove ${one ? 'it' : 'them'} from its `, { code: META }, '.'] };
  }
  const guess = one
    ? `Did you mean ${quote(meant[0].match)}?`
    : `Did you mean ${joinAll(meant.map(({ name, match }) => `${quote(match)} for ${quote(name)}`))}?`;
  return { cause, fix: [`${guess} Fix the ${one ? 'name' : 'names'} in its `, { code: META }, '.'] };
}
