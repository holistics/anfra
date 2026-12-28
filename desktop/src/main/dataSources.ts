// The project's data sources, in .anfra/data_sources.yml. The file is the user's: a change leaves their comments,
// and every value it isn't about, as they are written.
import {
  existsSync, readFileSync, realpathSync, renameSync, rmSync, statSync, writeFileSync,
} from 'node:fs';
import path from 'node:path';
import {
  isMap, isScalar, parseDocument, Scalar, type Document, type Pair,
} from 'yaml';
import type { DataSource, DataSourceChange } from '../bridge';
import { dataSourceType, type DataSourceType } from '../dataSourceTypes';
import type { Anfra } from './anfra';

const FILE_NAME = '.anfra/data_sources.yml';
const TEST_TIMEOUT_MS = 60_000;

const dataSourcesFile = (dir: string): string => path.join(dir, FILE_NAME);

/** Makes the file if the project has none, as in a fresh clone. */
export async function ensureDataSourcesFile (anfra: Anfra, dir: string): Promise<void> {
  if (!existsSync(dataSourcesFile(dir))) await anfra.initDataSources(dir);
}

/** The data sources, in the order of the file. None without one. */
export function readDataSources (dir: string): DataSource[] {
  return existsSync(dataSourcesFile(dir)) ? sourcesIn(read(dir)) : [];
}

export function saveDataSource (dir: string, change: DataSourceChange): void {
  const { name, isNew } = change;
  const type = dataSourceType(change.type);
  if (!type) throw new Error(`anfra Desktop can't connect to a database of type ${change.type}.`);
  const document = read(dir);
  const saved = sourcesIn(document).find((source) => source.name === name);
  if (isNew) {
    if (!/^[A-Za-z][A-Za-z0-9_]*$/.test(name)) throw new Error('A name is made of letters, digits and underscores, and starts with a letter.');
    if (saved) throw new Error(`This project already has a data source named ${name}. Choose another name, or edit that one.`);
    const sources = document.get('data_sources');
    if (!isMap(sources)) document.set('data_sources', document.createNode({}));
    else if (!sources.items.length) sources.flow = false;
    document.setIn(['data_sources', name], document.createNode({ type: type.name }));
  } else {
    if (!saved) throw new Error(`${FILE_NAME} no longer has a data source named ${name}.`);
    if (saved.readOnly) throw new Error(saved.readOnly);
    if (saved.type !== type.name) throw new Error(`${name} is now of another type in ${FILE_NAME}. Open it again to change it.`);
  }
  checkValues(dir, type, change);
  for (const part of ['connection', 'settings'] as const) {
    const kinds = new Map<string, string>((part === 'connection' ? type.fields : type.settings).map(({ key, kind }) => [key, kind]));
    for (const [key, value] of Object.entries(change[part])) {
      const at = ['data_sources', name, part, key];
      if (value) document.setIn(at, scalarOf(value, kinds.get(key)));
      else if (document.hasIn(at)) document.deleteIn(at);
    }
  }
  const settings = document.getIn(['data_sources', name, 'settings']);
  if (isMap(settings) && !settings.items.length) document.deleteIn(['data_sources', name, 'settings']);
  checkComplete(type, document.getIn(['data_sources', name, 'connection']));
  write(dir, document);
}

export function deleteDataSource (dir: string, name: string): void {
  const document = read(dir);
  if (document.hasIn(['data_sources', name])) document.deleteIn(['data_sources', name]);
  write(dir, document);
}

/** Runs a query that reads no table, and answers why it failed, if it did. */
export async function testDataSource (anfra: Anfra, dir: string, name: string): Promise<{ problem?: string }> {
  const source = readDataSources(dir).find((each) => each.name === name);
  if (!source) return { problem: `${FILE_NAME} no longer has a data source named ${name}.` };
  const signal = AbortSignal.timeout(TEST_TIMEOUT_MS);
  try {
    if (source.type === 'duckdb') checkFile(dir, source.connection.path);
    await anfra.query(dir, { dataSource: name, sql: source.type === 'oracledb' ? 'select 1 from dual' : 'select 1', signal });
    return {};
  } catch (err) {
    return { problem: signal.aborted ? "The database didn't answer in 60 seconds." : (err as Error).message };
  }
}

// Every value is read as the text that is written: the types of YAML would turn 007 into 7 on the way back.
function read (dir: string): Document {
  const document = parseDocument(readFileSync(dataSourcesFile(dir), 'utf8'), { schema: 'failsafe' });
  if (document.errors.length) throw new Error(`Couldn't read ${FILE_NAME}. ${document.errors[0].message}`);
  return document;
}

function write (dir: string, document: Document): void {
  const file = realpathSync(dataSourcesFile(dir));
  const indent = /^data_sources:.*\n(?:\s*#.*\n|\s*\n)*( +)\S/m.exec(readFileSync(file, 'utf8'))?.[1].length ?? 2;
  const text = document.toString({ lineWidth: 0, indent });
  const partial = `${file}.tmp`;
  try {
    writeFileSync(partial, text, { mode: statSync(file).mode });
    renameSync(partial, file);
  } finally {
    rmSync(partial, { force: true }); // it holds passwords, and Git doesn't ignore it
  }
}

function sourcesIn (document: Document): DataSource[] {
  const sources = document.get('data_sources');
  return isMap(sources) ? sources.items.map(sourceIn) : [];
}

function sourceIn ({ key, value }: Pair): DataSource {
  const name = textOf(key);
  const part = (part: string) => (isMap(value) ? value.get(part) : undefined);
  const type = String(part('type') ?? '');
  const known = dataSourceType(type);
  const connection = textsIn(part('connection'));
  const settings = textsIn(part('settings'));
  const fields = known?.fields.filter((field) => connection?.[field.key]) ?? [];
  let readOnly: string | undefined;
  if (!known) readOnly = `anfra Desktop has no form for the type ${type || 'of this data source'}. Change it in ${FILE_NAME}.`;
  else if (!connection || !settings) readOnly = `Its values aren't written one by one, so the form can't show them. Change it in ${FILE_NAME}.`;
  return {
    name,
    type,
    connection: Object.fromEntries(fields.filter((field) => !field.secret).map((field) => [field.key, connection![field.key]])),
    secrets: fields.filter((field) => field.secret).map((field) => field.key),
    settings: settings ?? {},
    ...readOnly && { readOnly },
  };
}

/** The values of a map that holds only texts. Undefined for anything else, such as a reference to a whole connection. */
function textsIn (node: unknown): Record<string, string> | undefined {
  if (node === undefined || node === null || node === '') return {};
  if (!isMap(node)) return undefined;
  const texts: Record<string, string> = {};
  for (const { key, value } of node.items) {
    if (textOf(key) === '<<' || (value && !isScalar(value))) return undefined;
    const text = textOf(value);
    texts[textOf(key)] = isScalar(value) && value.type === 'PLAIN' && /^(~|null)$/i.test(text) ? '' : text;
  }
  return texts;
}

// A node that was just added to the document can be a plain value.
const textOf = (node: unknown) => String((isScalar(node) ? node.value : node) ?? '');

const isReference = (value: string) => /^\$\{[^}]*\}$/.test(value);

// anfra's own YAML reads more texts as numbers or dates than this one does, so a text is always quoted.
function scalarOf (value: string, kind: string | undefined): Scalar {
  const scalar = new Scalar(value);
  const plain = (kind === 'number' || kind === 'boolean') && !isReference(value);
  if (value.includes('\n')) scalar.type = 'BLOCK_LITERAL';
  else scalar.type = plain ? 'PLAIN' : 'QUOTE_DOUBLE';
  return scalar;
}

function checkValues (dir: string, type: DataSourceType, { connection, settings }: DataSourceChange): void {
  const check = (given: Record<string, string>, known: { key: string, label: string, kind: string }[]) => {
    for (const [key, value] of Object.entries(given)) {
      const field = known.find((each) => each.key === key);
      if (!field) throw new Error(`${type.label} has no ${key}.`);
      if (!value) continue;
      checkReferences(field.label, value);
      if (field.kind === 'number' && !isReference(value) && !/^[1-9]\d*$/.test(value)) throw new Error(`${field.label} has to be a whole number, 1 or more.`);
      if (field.kind === 'boolean' && !/^(true|false)$/.test(value)) throw new Error(`${field.label} has to be true or false.`);
      if (field.kind === 'file') checkFile(dir, value);
    }
  };
  check(connection, type.fields);
  check(settings, type.settings);
}

/** anfra reads none of the data sources while one has a reference it can't read (internal/datasource/reference.go). */
function checkReferences (label: string, value: string): void {
  if (/^\$\{[A-Za-z_]\w*(:-[^}|]*)?\|fromjson\}$/.test(value)) return;
  const rest = value.replaceAll('$${', '').replace(/\$\{[A-Za-z_]\w*(:-[^}|]*)?\}/g, '');
  if (rest.includes('${')) throw new Error(`${label} has a \${ that doesn't refer to a variable. Write \${NAME} for a variable, or $\${ for a literal \${.`);
}

/** anfra makes a new, empty database when there is none at the path, so a wrong one would seem to work. */
function checkFile (dir: string, database = ''): void {
  const [file] = database.split('?'); // DuckDB's options come after it
  if (!file || file === ':memory:' || file.includes('${')) return;
  if (!statSync(path.resolve(dir, file), { throwIfNoEntry: false })?.isFile()) throw new Error(`There is no file at ${path.resolve(dir, file)}.`);
}

function checkComplete (type: DataSourceType, connection: unknown): void {
  const texts = textsIn(connection) ?? {};
  const missing = type.fields.filter((field) => field.required && !texts[field.key]).map((field) => field.label);
  if (missing.length) throw new Error(`Fill in ${missing.join(', ')}.`);
  if (type.anyOf && !type.anyOf.some((key) => texts[key])) {
    throw new Error(`Fill in ${type.fields.filter((field) => type.anyOf!.includes(field.key)).map((field) => field.label).join(' or ')}.`);
  }
}
