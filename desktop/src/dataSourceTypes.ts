// The databases a data source can be, and what the form for each asks for. A copy of anfra Cloud's list
// (internal/bi/datasources/catalog.go there), plus DuckDB, which reads a file on this computer.

export interface DataSourceType {
  /** The type, as data_sources.yml has it. */
  name: string;
  label: string;
  /** The keys of its connection, in the order the form asks for them. */
  fields: ConnectionField[];
  /** Fields of which at least one must have a value, beyond the required ones. */
  anyOf?: string[];
  settings: DataSourceSetting[];
}

export interface ConnectionField {
  key: string;
  label: string;
  kind: 'text' | 'number' | 'multiline' | 'file';
  /** The page is never told its value. */
  secret?: true;
  required?: true;
  placeholder?: string;
  /** The setting that has to be on for this one to have an effect. */
  with?: string;
}

/** How the query engine connects and queries. Every one is optional. */
export interface DataSourceSetting {
  key: string;
  label: string;
  kind: 'number' | 'boolean' | 'text';
  summary: string;
  placeholder?: string;
  /** The setting that has to be on for this one to have an effect. */
  with?: string;
}

const host: ConnectionField = { key: 'host', label: 'Host', kind: 'text', required: true, placeholder: 'db.example.com' };
const port = (placeholder: string): ConnectionField => ({ key: 'port', label: 'Port', kind: 'number', required: true, placeholder });
const user: ConnectionField = { key: 'user', label: 'User', kind: 'text', required: true };
const password: ConnectionField = { key: 'password', label: 'Password', kind: 'text', secret: true };
const dbname: ConnectionField = { key: 'dbname', label: 'Database', kind: 'text', required: true };
const catalog: ConnectionField = { key: 'catalog', label: 'Catalog', kind: 'text', required: true };
const sslRootCert: ConnectionField = { key: 'ssl_root_cert', label: 'CA certificate (PEM)', kind: 'multiline', placeholder: '-----BEGIN CERTIFICATE-----', with: 'verify_ssl' };

const connectTimeout: DataSourceSetting = { key: 'connect_timeout_ms', label: 'Connect timeout (ms)', kind: 'number', summary: 'How long to wait for a connection', placeholder: '10000' };
const statementTimeout: DataSourceSetting = { key: 'statement_timeout_ms', label: 'Query timeout (ms)', kind: 'number', summary: "How long a query may run before it is cancelled. Without one, only the database's own limit applies." };
const requireSsl: DataSourceSetting = { key: 'require_ssl', label: 'Require SSL', kind: 'boolean', summary: 'Refuse to connect without SSL' };
const verifySsl: DataSourceSetting = { key: 'verify_ssl', label: "Verify the server's certificate", kind: 'boolean', summary: 'Check it, and the host name, against the CA certificate', with: 'require_ssl' };

export const DATA_SOURCE_TYPES: DataSourceType[] = [
  { name: 'postgresql', label: 'PostgreSQL', fields: [host, port('5432'), dbname, user, password, sslRootCert], settings: [connectTimeout, statementTimeout, requireSsl, verifySsl] },
  {
    name: 'snowflake',
    label: 'Snowflake',
    fields: [
      { ...host, label: 'Account host', placeholder: 'xy12345.ap-southeast-1.snowflakecomputing.com' },
      port('443'),
      dbname,
      user,
      { key: 'warehouse', label: 'Warehouse', kind: 'text', required: true, placeholder: 'COMPUTE_WH' },
      password,
      { key: 'private_key', label: 'Private key (PKCS#8 PEM)', kind: 'multiline', secret: true, placeholder: '-----BEGIN PRIVATE KEY-----' },
    ],
    anyOf: ['password', 'private_key'],
    settings: [statementTimeout],
  },
  {
    name: 'bigquery',
    label: 'BigQuery',
    fields: [
      { key: 'project_id', label: 'Project ID', kind: 'text', required: true },
      { key: 'credentials_json', label: 'Service account key (JSON)', kind: 'multiline', secret: true, required: true, placeholder: '{"type": "service_account", ...}' },
    ],
    settings: [
      statementTimeout,
      { key: 'maximum_bytes_billed', label: 'Maximum bytes billed', kind: 'number', summary: "Fail a query that would bill more than this, rather than run it. Without one, only the project's own limit applies." },
    ],
  },
  { name: 'redshift', label: 'Amazon Redshift', fields: [host, port('5439'), dbname, user, password, sslRootCert], settings: [connectTimeout, statementTimeout, requireSsl, verifySsl] },
  {
    name: 'databricks',
    label: 'Databricks',
    fields: [
      host,
      port('443'),
      { key: 'http_path', label: 'HTTP path', kind: 'text', required: true, placeholder: '/sql/1.0/warehouses/...' },
      catalog,
      { key: 'access_token', label: 'Access token', kind: 'text', secret: true },
    ],
    settings: [statementTimeout],
  },
  {
    name: 'duckdb',
    label: 'DuckDB',
    fields: [{ key: 'path', label: 'Database file', kind: 'file', required: true, placeholder: '/home/me/data/shop.duckdb' }],
    settings: [],
  },
  {
    name: 'motherduck',
    label: 'MotherDuck',
    fields: [
      { key: 'token', label: 'Token', kind: 'text', secret: true, required: true },
      { key: 'dbname', label: 'Database', kind: 'text' },
      { key: 'default_dbname', label: 'Default database', kind: 'text' },
    ],
    settings: [connectTimeout, statementTimeout],
  },
  {
    name: 'mysql',
    label: 'MySQL',
    fields: [host, port('3306'), dbname, user, password],
    settings: [
      connectTimeout,
      statementTimeout,
      requireSsl,
      { key: 'sql_modes', label: 'SQL modes', kind: 'text', summary: "The session's sql_mode, separated by commas. Without any, the server's.", placeholder: 'ANSI_QUOTES' },
      { key: 'collation', label: 'Collation', kind: 'text', summary: "The connection's collation. Without one, the driver's.", placeholder: 'utf8mb4_general_ci' },
    ],
  },
  {
    name: 'sqlserver',
    label: 'SQL Server',
    fields: [{ ...host, placeholder: 'db.example.com or host\\instance' }, port('1433'), dbname, user, password],
    settings: [connectTimeout, statementTimeout],
  },
  {
    name: 'clickhouse',
    label: 'ClickHouse',
    fields: [host, port('9000'), dbname, user, password, sslRootCert],
    settings: [{ ...connectTimeout, placeholder: '1000' }, statementTimeout, requireSsl, verifySsl],
  },
  {
    name: 'aws_athena',
    label: 'Amazon Athena',
    fields: [
      { key: 'region', label: 'Region', kind: 'text', required: true, placeholder: 'us-east-1' },
      { key: 'access_key_id', label: 'Access key ID', kind: 'text', required: true },
      { key: 'secret_access_key', label: 'Secret access key', kind: 'text', secret: true, required: true },
      { key: 'result_bucket_url', label: 'Result bucket URL', kind: 'text', required: true, placeholder: 's3://bucket/path/' },
      { key: 'database', label: 'Database', kind: 'text' },
      { key: 'catalog', label: 'Catalog', kind: 'text', placeholder: 'AwsDataCatalog' },
      { key: 'work_group', label: 'Work group', kind: 'text' },
    ],
    settings: [statementTimeout],
  },
  {
    name: 'prestodb',
    label: 'Presto / Trino',
    fields: [host, port('8080'), catalog, user, password, sslRootCert],
    settings: [
      statementTimeout,
      requireSsl,
      { ...verifySsl, summary: "Check it, and the host name, against the CA certificate, or against this computer's when there is none" },
      { key: 'use_trino_driver', label: 'Trino', kind: 'boolean', summary: "Connect with Trino's driver, for a Trino server" },
    ],
  },
  {
    name: 'oracledb',
    label: 'Oracle',
    fields: [host, port('1521'), { key: 'service_name', label: 'Service name', kind: 'text', required: true }, user, password],
    settings: [connectTimeout, statementTimeout],
  },
];

export const dataSourceType = (name: string): DataSourceType | undefined => DATA_SOURCE_TYPES.find((type) => type.name === name);
