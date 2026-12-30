/**
 * Reading a page's template params block, its `<script type="application/anfra-template-params">`,
 * for `Anfra.templateParams()`. A server reads the same script from the definition's text
 * (shared/repoformat/templateparams.go). The two run the same cases
 * (shared/repoformat/testdata/templateparams.json), so a change to one is a change to both.
 */
import { ValidationError } from '../common/errors';
import { withSuggestion } from '../common/suggest';
import {
  assertStrings, objectAt, objectOf, readDataScript, refuse, type DataScript,
} from './dataScript';

/**
 * The names a page's code uses, each by a key of the author's. Reading a key that isn't there throws
 * a `ValidationError`.
 */
export interface TemplateParams {
  /** Datasets, by fqn. */
  readonly datasets: Readonly<Record<string, string>>;
  readonly models: Readonly<Record<string, string>>;
  /** Fields (`orders.status`) and metrics (`revenue`), or AQL expressions. */
  readonly fields: Readonly<Record<string, string>>;
  /** Values of fields, as they are stored. */
  readonly values: Readonly<Record<string, string>>;
}

const TEMPLATE_PARAMS: DataScript = {
  type: 'application/anfra-template-params',
  name: 'template params block',
  reader: 'Anfra.templateParams()',
  missingAdvice: 'Write the names in one, above that script, since a script sees only what comes before it.',
  fillAdvice: 'Write the value out.',
};

const NAME_SECTIONS = ['datasets', 'models', 'fields'] as const;

/** The template params block in `doc`, as far as the page is parsed: what is above the running script. */
export function readTemplateParams (doc: Document): TemplateParams {
  return readDataScript(doc, TEMPLATE_PARAMS, namesOf);
}

function namesOf (root: unknown): TemplateParams {
  const block = objectOf(root, [], [...NAME_SECTIONS, 'values']);
  const [datasets, models, fields] = NAME_SECTIONS.map((section) => {
    const names = objectAt(block[section], [section]);
    assertStrings(names, [section], Object.keys(names));
    const empty = Object.keys(names).find((key) => names[key] === '');
    if (empty !== undefined) refuse([section, empty], 'is empty. Write the name it stands for');
    return Object.entries(names as Record<string, string>);
  });
  const fieldKeys = fields.map(([key]) => key);
  const values = Object.entries(objectAt(block.values, ['values'])).map(([key, named]): [string, string] => {
    const path = ['values', key];
    const { field, value } = objectOf(named, path, ['field', 'value']);
    assertStrings({ field, value }, path, ['field', 'value']);
    if (value === undefined) refuse(path, 'has no value');
    if (field === undefined) refuse(path, "has no field. Name the key in fields of the field it's a value of");
    if (!fieldKeys.includes(field as string)) {
      refuse([...path, 'field'], withSuggestion(
        `is ${JSON.stringify(field)}, which isn't a key in fields. Write the key of the field it's a value of.`, field as string, fieldKeys,
      ));
    }
    return [key, value as string];
  });
  return Object.freeze({
    datasets: sectionOf('datasets', datasets),
    models: sectionOf('models', models),
    fields: sectionOf('fields', fields),
    values: sectionOf('values', values),
  });
}

/** `entries` as a read-only object that throws for a key it lacks, one every object inherits included. */
function sectionOf (section: string, entries: [key: string, name: string][]): Readonly<Record<string, string>> {
  const names = Object.create(null) as Record<string, string>;
  entries.forEach(([key, name]) => { names[key] = name; });
  return new Proxy(Object.freeze(names), {
    get (target, key) {
      // JavaScript itself looks up symbols, toJSON to serialize the object, and then to await it.
      if (typeof key === 'symbol' || key === 'toJSON' || key === 'then' || key in target) return Reflect.get(target, key) as unknown;
      throw new ValidationError(withSuggestion(`The template params block has no '${key}' in ${section}.`, key, Object.keys(target)), key);
    },
  });
}
