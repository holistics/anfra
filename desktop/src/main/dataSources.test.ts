import {
  existsSync, mkdirSync, mkdtempSync, readFileSync, statSync, writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { beforeEach, describe, expect, it } from 'vitest';
import { deleteDataSource, readDataSources, saveDataSource } from './dataSources';

const FILE = `# The team's databases.
data_sources:
  # Sales, read only
  warehouse:
    type: postgresql
    connection:
      host: \${PG_HOST} # from .env
      port: 5432
      user: analyst
      password: 'p@ss: word'
      dbname: analytics
      application_name: 007
    settings:
      statement_timeout_ms: 1_000
  whole:
    type: mysql
    connection: \${MYSQL|fromjson}
`;

let dir: string;
let file: string;
const text = () => readFileSync(file, 'utf8');
beforeEach(() => {
  dir = mkdtempSync(path.join(tmpdir(), 'anfra-desktop-'));
  file = path.join(dir, '.anfra/data_sources.yml');
  mkdirSync(path.dirname(file));
  writeFileSync(file, FILE, { mode: 0o600 });
});
const change = { name: 'warehouse', type: 'postgresql', isNew: false, connection: {}, settings: {} };
const added = {
  name: 'shop', type: 'postgresql', isNew: true, connection: { host: 'localhost', port: '5432', user: 'me', dbname: 'shop' }, settings: {},
};

describe('readDataSources', () => {
  it('gives what the file says, but no secret, and no key it does not know', () => {
    const [warehouse, whole] = readDataSources(dir);
    expect(warehouse).toEqual({
      name: 'warehouse',
      type: 'postgresql',
      connection: { host: '${PG_HOST}', port: '5432', user: 'analyst', dbname: 'analytics' },
      secrets: ['password'],
      settings: { statement_timeout_ms: '1_000' },
    });
    expect(whole).toMatchObject({ name: 'whole', connection: {}, readOnly: expect.stringContaining('data_sources.yml') });
  });

  it('has none without a file', () => {
    expect(readDataSources(mkdtempSync(path.join(tmpdir(), 'anfra-desktop-')))).toEqual([]);
  });

  it('says where the file is wrong', () => {
    writeFileSync(file, 'data_sources:\n  a: [');
    expect(() => readDataSources(dir)).toThrow(/data_sources\.yml.*line 2/s);
  });
});

describe('saveDataSource', () => {
  it('changes only what it is given, and leaves the rest as it is written', () => {
    saveDataSource(dir, { ...change, connection: { user: 'reader', port: '6543' } });
    expect(text()).toBe(FILE.replace('user: analyst', 'user: "reader"').replace('5432', '6543'));
    expect(statSync(file).mode & 0o777).toBe(0o600);
  });

  it('writes a text so that it stays a text, whatever it looks like', () => {
    saveDataSource(dir, { ...change, connection: { password: '1_000' } });
    expect(text()).toContain('password: "1_000"');
  });

  it('adds a data source, also to a file that has none', () => {
    writeFileSync(file, '# none yet\ndata_sources:\n');
    saveDataSource(dir, { ...added, settings: { require_ssl: 'true' } });
    expect(text()).toBe(`# none yet
data_sources:
  shop:
    type: postgresql
    connection:
      host: "localhost"
      port: 5432
      user: "me"
      dbname: "shop"
    settings:
      require_ssl: true
`);
  });

  it('removes a value that is empty, and the settings with the last of them', () => {
    saveDataSource(dir, { ...change, connection: { password: '' }, settings: { statement_timeout_ms: '' } });
    expect(readDataSources(dir)[0]).toMatchObject({ secrets: [], settings: {} });
    expect(text()).not.toContain('settings');
  });

  it.each([
    ['a name that is taken', { ...added, name: 'warehouse' }, /already/],
    ['a name that models can\'t use', { ...added, name: 'my shop' }, /letters/],
    ['a required field without a value', { ...change, connection: { host: '' } }, /Host/],
    ['a port that is no number', { ...change, connection: { port: 'abc' } }, /Port/],
    ['a reference that anfra can\'t read, which would fail every data source', { ...change, connection: { password: 'a${b' } }, /Password.*\$\$\{/],
    ['a data source it can\'t change', { ...change, name: 'whole', type: 'mysql' }, /data_sources\.yml/],
    ['neither a password nor a key', { ...added, type: 'snowflake', connection: { ...added.connection, warehouse: 'WH' } }, /Password or Private key/],
    ['a DuckDB file that isn\'t there, which anfra would create', { ...added, type: 'duckdb', connection: { path: '/nowhere/shop.duckdb' } }, /no file/],
  ])('refuses %s', (_what, refused, why) => {
    expect(() => saveDataSource(dir, refused)).toThrow(why);
    expect(text()).toBe(FILE);
  });
});

it('takes a DuckDB file by its path in the project, with options, as the sample has it', () => {
  writeFileSync(path.join(dir, 'shop.duckdb'), '');
  saveDataSource(dir, { ...added, type: 'duckdb', connection: { path: 'shop.duckdb?access_mode=read_only' } });
  expect(readDataSources(dir).at(-1)?.connection).toEqual({ path: 'shop.duckdb?access_mode=read_only' });
});

it('deletes a data source, and keeps the others', () => {
  deleteDataSource(dir, 'warehouse');
  expect(readDataSources(dir).map(({ name }) => name)).toEqual(['whole']);
  deleteDataSource(dir, 'whole');
  expect(readDataSources(dir)).toEqual([]);
  expect(existsSync(file)).toBe(true);
});
