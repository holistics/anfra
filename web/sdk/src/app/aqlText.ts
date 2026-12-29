/**
 * The little of a query's AQL text that plugins and selections read: what it declares before its
 * `explore`, the conditions of the explore's own `filters { }`, and the entries of its
 * `dimensions { }`. `breakdown` rewrites those, and its `sorts { }` with them; a selection reads its
 * dates' grains from them. Not a parser (the SDK parses no AQL, docs/adr/0001): a scan that knows
 * strings, `//` comments, `@(...)` dates and bracket depth, enough to find those blocks and split a
 * block at its commas. What it can't read, it leaves out.
 */

const IDENTIFIER = /[A-Za-z_][A-Za-z0-9_]*/y;

/** Where the code resumes after a string, comment or date literal starting at `i`; `i` when none does. */
function skipLiteral (text: string, i: number): number {
  const c = text[i];
  if (c === '/' && text[i + 1] === '/') {
    const end = text.indexOf('\n', i);
    return end < 0 ? text.length : end;
  }
  if (c === '"' || c === "'" || c === '`') {
    for (let j = i + 1; j < text.length; j += 1) {
      if (text[j] === '\\') j += 1;
      else if (text[j] === c) return j + 1;
    }
    return text.length;
  }
  if (c === '@' && text[i + 1] === '(') {
    const end = text.indexOf(')', i);
    return end < 0 ? text.length : end + 1;
  }
  return i;
}

const OPENERS: Record<string, string> = { '(': ')', '[': ']', '{': '}' };

/** The index just past the bracket matching the one at `open`; undefined when it isn't closed. */
function closing (text: string, open: number): number | undefined {
  let depth = 0;
  for (let i = open; i < text.length;) {
    const next = skipLiteral(text, i);
    if (next !== i) { i = next; continue; }
    if (text[i] in OPENERS) depth += 1;
    else if (text[i] === ')' || text[i] === ']' || text[i] === '}') {
      depth -= 1;
      if (depth === 0) return i + 1;
    }
    i += 1;
  }
  return undefined;
}

interface Block {
  /** Where its name starts. */
  start: number;
  /** Its `{`. */
  open: number;
  /** Just past its `}`. */
  end: number;
}

/** The `<name> { ... }` block at the top level of `text[from, to)`, if there is one. */
function blockNamed (text: string, name: string, from = 0, to = text.length): Block | undefined {
  for (let i = from; i < to;) {
    const next = skipLiteral(text, i);
    if (next !== i) { i = next; continue; }
    if (text[i] in OPENERS) {
      i = closing(text, i) ?? to;
      continue;
    }
    IDENTIFIER.lastIndex = i;
    const word = IDENTIFIER.exec(text);
    if (!word) { i += 1; continue; }
    const after = i + word[0].length;
    const open = text.slice(after, to).search(/\S/) + after;
    // Only a whole word: `my_explore {` is not `explore {`.
    const whole = i === 0 || !/[A-Za-z0-9_.]/.test(text[i - 1]);
    if (whole && word[0] === name && text[open] === '{') {
      const end = closing(text, open);
      return end === undefined ? undefined : { start: i, open, end };
    }
    i = after;
  }
  return undefined;
}

/**
 * What the query declares before its `explore` (a query-local `dimension orders.kind = ...;`): kept,
 * since the point's conditions may name what it declares.
 */
export function preambleOf (aql: string): string {
  const explore = blockNamed(aql, 'explore');
  return explore ? aql.slice(0, explore.start).trim() : '';
}

/** The text with its comments taken out, and its parts split at the top level's commas. */
function splitTopLevel (text: string): string[] {
  const parts: string[] = [];
  let current = '';
  for (let i = 0; i < text.length;) {
    const next = skipLiteral(text, i);
    if (next !== i) {
      if (!text.startsWith('//', i)) current += text.slice(i, next);
      i = next;
      continue;
    }
    if (text[i] in OPENERS) {
      const end = closing(text, i) ?? text.length;
      current += text.slice(i, end);
      i = end;
      continue;
    }
    if (text[i] === ',') {
      parts.push(current);
      current = '';
    } else {
      current += text[i];
    }
    i += 1;
  }
  parts.push(current);
  return parts.map((part) => part.trim()).filter(Boolean);
}

/**
 * The bare names a condition reads, outside its literals: not a model (`orders.`), a field
 * (`.status`) or a function (`sum(`). An explore's alias is one; so are words like `and`.
 */
export function bareNames (condition: string): Set<string> {
  const names = new Set<string>();
  for (let i = 0; i < condition.length;) {
    const next = skipLiteral(condition, i);
    if (next !== i) { i = next; continue; }
    IDENTIFIER.lastIndex = i;
    const word = IDENTIFIER.exec(condition);
    if (!word || (i > 0 && /[A-Za-z0-9_]/.test(condition[i - 1]))) { i += 1; continue; }
    const after = i + word[0].length;
    const following = condition.slice(after).match(/^\s*(\S)/)?.[1];
    if (condition[i - 1] !== '.' && following !== '.' && following !== '(') names.add(word[0]);
    i = after;
  }
  return names;
}

/**
 * The conditions of the explore's own `filters { }`, each as written, its comments taken out;
 * empty when it has none.
 */
export function exploreFilters (aql: string): string[] {
  const explore = blockNamed(aql, 'explore');
  if (!explore) return [];
  const filters = blockNamed(aql, 'filters', explore.open + 1, explore.end - 1);
  return filters ? splitTopLevel(aql.slice(filters.open + 1, filters.end - 1)) : [];
}


/** One entry of an explore's `dimensions { }`: `alias: expression`, or a bare `model.field`. */
export interface DimensionEntry {
  /** The name it is given, when it gives one. */
  alias?: string;
  /** What it groups by, as written, its comments taken out. */
  expression: string;
}

const ALIASED = /^([A-Za-z_][A-Za-z0-9_]*)\s*:(?!:)\s*([\s\S]+)$/;

/**
 * The entries of the explore's `dimensions { }`, in order; empty when it has none, and undefined
 * when the AQL has no explore this can read.
 */
export function exploreDimensions (aql: string): DimensionEntry[] | undefined {
  const explore = blockNamed(aql, 'explore');
  if (!explore) return undefined;
  const dimensions = blockNamed(aql, 'dimensions', explore.open + 1, explore.end - 1);
  if (!dimensions) return [];
  return splitTopLevel(aql.slice(dimensions.open + 1, dimensions.end - 1)).map((part) => {
    const match = ALIASED.exec(part);
    return match ? { alias: match[1], expression: match[2].trim() } : { expression: part };
  });
}

/** The explore's block of this name, taken out of the AQL; the AQL as it is when it has none. */
export function withoutExploreBlock (aql: string, name: string): string {
  const explore = blockNamed(aql, 'explore');
  const block = explore && blockNamed(aql, name, explore.open + 1, explore.end - 1);
  return block ? aql.slice(0, block.start) + aql.slice(block.end) : aql;
}

/**
 * The AQL with the explore's `sorts { }` naming columns by their new names. Only a bare name is one:
 * `orders.country` and `sum(` stay.
 */
export function withSortsRenamed (aql: string, renamed: Readonly<Record<string, string>>): string {
  const explore = blockNamed(aql, 'explore');
  const sorts = explore && blockNamed(aql, 'sorts', explore.open + 1, explore.end - 1);
  if (!sorts) return aql;
  let text = '';
  for (let i = sorts.open; i < sorts.end;) {
    const next = skipLiteral(aql, i);
    if (next !== i) { text += aql.slice(i, next); i = next; continue; }
    IDENTIFIER.lastIndex = i;
    const word = IDENTIFIER.exec(aql)?.[0];
    if (!word) { text += aql[i]; i += 1; continue; }
    const isBare = !/[A-Za-z0-9_.]/.test(aql[i - 1]) && !/^\s*[.(]/.test(aql.slice(i + word.length));
    text += isBare && Object.hasOwn(renamed, word) ? renamed[word] : word;
    i += word.length;
  }
  return aql.slice(0, sorts.open) + text + aql.slice(sorts.end);
}

const FIELD = /^([A-Za-z_]\w*)\.([A-Za-z_]\w*)$/;
const TRUNCATED = /^date_trunc\(\s*([A-Za-z_]\w*)\.([A-Za-z_]\w*)\s*,\s*(['"])(\w+)\3\s*\)$/;

/** The dataset's field an expression is, by itself or as a date at a grain (`date_trunc(orders.created_at, 'month')`); undefined when it is anything else. */
export function fieldAtGrain (expression: string): { model: string, field: string, grain?: string } | undefined {
  const bare = FIELD.exec(expression);
  if (bare) return { model: bare[1], field: bare[2] };
  const truncated = TRUNCATED.exec(expression);
  return truncated ? { model: truncated[1], field: truncated[2], grain: truncated[4] } : undefined;
}

const entryText = (entry: DimensionEntry) => (entry.alias ? `${entry.alias}: ${entry.expression}` : entry.expression);

/**
 * The AQL with the explore's `dimensions { }` replaced by these entries: added after `explore {`
 * when it has none, and taken out when there are none. Everything else stays as written; the
 * block's own comments go. Undefined when the AQL has no explore this can read.
 */
export function withExploreDimensions (aql: string, entries: readonly DimensionEntry[]): string | undefined {
  const explore = blockNamed(aql, 'explore');
  if (!explore) return undefined;
  const dimensions = blockNamed(aql, 'dimensions', explore.open + 1, explore.end - 1);
  const block = entries.length ? `dimensions {\n    ${entries.map(entryText).join(',\n    ')}\n  }` : '';
  if (dimensions) {
    // Taking the block out takes the whitespace after it too, so no blank line is left.
    const end = block ? dimensions.end : dimensions.end + (/^\s*/.exec(aql.slice(dimensions.end))?.[0].length ?? 0);
    return aql.slice(0, dimensions.start) + block + aql.slice(end);
  }
  if (!block) return aql;
  return `${aql.slice(0, explore.open + 1)}\n  ${block}${aql.slice(explore.open + 1)}`;
}
