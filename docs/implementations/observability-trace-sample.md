# The trace sample's first content

The data source, model, dataset and questions for `holistics/anfra-sample-traces` ([observability](../designs/observability.md#querying-traces-through-anfra)), checked against a real store. Kept here until the sample repo ships.

Read them the way you read any data with anfra: add the store as a data source, model its spans in AML, and ask with AQL, in whichever repo you choose. An agent can do each step.

## Add the store as a data source

In `.anfra/data_sources.yml`, under `data_sources:`, with the ClickHouse port from the comments in the stack's compose file:

```yaml
  anfra_traces:
    type: clickhouse
    connection:
      host: localhost
      port: 9000    # this stack's ClickHouse port
      dbname: anfra_traces
      user: anfra
      password: anfra
```

When `anfra publish` offers to create `anfra_traces` on the org, answer no: the store runs on this machine only, so the org's server can't reach it. The model and dataset below are published like any others, but queries on them fail on the org.

## Model the spans

Every span is a row of the store's `otel_traces` table. This model makes each one a row with fields: what the span is, which command it belongs to, how long it took, and what anfra recorded on it. Save it as `models/anfra_traces/anfra_spans.model.aml`:

```aml
// Each span anfra and its sidecars recorded: one row of otel_traces.
Model anfra_spans {
  type: 'table'
  label: 'anfra spans'
  description: 'Each step anfra and its sidecars recorded: a command, an op, a call to a sidecar, a query.'
  data_source_name: 'anfra_traces'
  table_name: 'otel_traces'

  dimension span_id {
    label: 'Span Id'
    type: 'text'
    primary_key: true
    definition: @sql {{ #SOURCE.SpanId }};;
  }
  dimension trace_id {
    label: 'Trace Id'
    type: 'text'
    description: 'The command the span belongs to: every span of one command shares it.'
    definition: @sql {{ #SOURCE.TraceId }};;
  }
  dimension parent_span_id {
    label: 'Parent Span Id'
    type: 'text'
    hidden: true
    definition: @sql {{ #SOURCE.ParentSpanId }};;
  }
  dimension name {
    label: 'Name'
    type: 'text'
    description: 'What the span is: the command (anfra query), the op (anfra.op.core.query), a sidecar call.'
    definition: @sql {{ #SOURCE.SpanName }};;
  }
  dimension service {
    label: 'Service'
    type: 'text'
    description: 'The process that recorded it: anfra, anfra-node or canal-query.'
    definition: @sql {{ #SOURCE.ServiceName }};;
  }
  dimension started_at {
    label: 'Started At'
    type: 'datetime'
    definition: @sql {{ #SOURCE.Timestamp }};;
  }
  dimension start_time {
    label: 'Start Time'
    type: 'text'
    description: 'When the span started, to the microsecond, to order the spans of one command.'
    definition: @sql formatDateTime({{ #SOURCE.Timestamp }}, '%F %T.%f');;
  }
  dimension duration_ms {
    label: 'Duration (ms)'
    type: 'number'
    definition: @sql round({{ #SOURCE.Duration }} / 1e6, 1);;
  }
  dimension status {
    label: 'Status'
    type: 'text'
    description: 'Ok, Error, or Unset.'
    definition: @sql replaceOne({{ #SOURCE.StatusCode }}, 'STATUS_CODE_', '');;
  }
  dimension is_command {
    label: 'Is Command'
    type: 'truefalse'
    description: 'Whether the span is a whole anfra command, the root of its trace.'
    definition: @sql {{ #SOURCE.ParentSpanId }} = '' AND {{ #SOURCE.ServiceName }} = 'anfra';;
  }
  dimension op {
    label: 'Op'
    type: 'text'
    description: 'The op the span ran, such as core.query. Empty on spans that are not an op.'
    definition: @sql {{ #SOURCE.SpanAttributes }}['anfra.op'];;
  }
  dimension error_code {
    label: 'Error Code'
    type: 'text'
    description: 'The error code, when the span failed.'
    definition: @sql nullIf({{ #SOURCE.SpanAttributes }}['error.type'], '');;
  }
  dimension query_id {
    label: 'Query Id'
    type: 'text'
    description: 'The query run, on the span of an op that ran a query.'
    definition: @sql nullIf({{ #SOURCE.SpanAttributes }}['anfra.query.id'], '');;
  }
  dimension query_kind {
    label: 'Query Kind'
    type: 'text'
    description: 'aql or sql.'
    definition: @sql nullIf({{ #SOURCE.SpanAttributes }}['anfra.query.kind'], '');;
  }
  dimension dataset {
    label: 'Dataset'
    type: 'text'
    description: 'The AQL query dataset.'
    definition: @sql nullIf({{ #SOURCE.SpanAttributes }}['anfra.dataset'], '');;
  }
  dimension data_source {
    label: 'Data Source'
    type: 'text'
    definition: @sql nullIf({{ #SOURCE.SpanAttributes }}['anfra.data_source'], '');;
  }
  dimension warehouse {
    label: 'Warehouse'
    type: 'text'
    description: 'The data source type, such as postgresql or duckdb.'
    definition: @sql nullIf({{ #SOURCE.SpanAttributes }}['db.system.name'], '');;
  }
  dimension returned_rows {
    label: 'Returned Rows'
    type: 'number'
    definition: @sql toInt64OrNull({{ #SOURCE.SpanAttributes }}['db.response.returned_rows']);;
  }

  measure spans {
    label: 'Spans'
    type: 'number'
    definition: @aql count(anfra_spans.span_id);;
  }
  measure avg_ms {
    label: 'Average (ms)'
    type: 'number'
    definition: @aql avg(anfra_spans.duration_ms);;
  }
  measure p95_ms {
    label: '95th percentile (ms)'
    type: 'number'
    definition: @aql round(percentile_cont(anfra_spans.duration_ms, 0.95), 1);;
  }
  measure max_ms {
    label: 'Slowest (ms)'
    type: 'number'
    definition: @aql max(anfra_spans.duration_ms);;
  }
}
```

And a dataset to ask it through, as `datasets/anfra_traces.dataset.aml`:

```aml
Dataset anfra_traces {
  label: 'anfra traces'
  description: 'What each anfra command did, from the observability stack: its steps, their timings, the queries it ran and how they ended.'
  data_source_name: 'anfra_traces'
  models: [anfra_spans]
  relationships: []
}
```

Then check both with `anfra validate`.

Each command is one trace: every span of it shares a `trace_id`. Its root span is the command (`anfra query`), and the op's span (`anfra.op.core.query`) holds what the op did, as these attributes, which the model above makes fields:

| Attribute | What it holds |
|---|---|
| `anfra.op` | The op, such as `core.query` |
| `error.type` | The error code, when the op failed |
| `anfra.query.id` | The query run's id |
| `anfra.query.kind` | `aql` or `sql` |
| `anfra.dataset` | The AQL query's dataset |
| `anfra.data_source` | The data source the query ran on |
| `db.system.name` | The data source's type, such as `postgresql` or `duckdb` |
| `anfra.warehouse.query_id` | The warehouse's own id for the query, when it gives one |
| `db.response.returned_rows` | The rows the warehouse returned |
| `anfra.query.bytes_scanned` | The bytes the warehouse scanned, when it reports them |
| `anfra.target` | For `show` and `validate`: the dataset, or the files, asked about |
| `anfra.problem_count` | For `validate`: the problems found |

`anfra.dataset`, `anfra.data_source` and `anfra.target` are filled only when data is recorded, as it is by default.

A query's steps are span events on the op's span, each at the time it started: `compiling_query`, `connecting_to_dw`, `executing_query`, `fetching_query_result`. The model above has one row per span, so they aren't in it.

## Questions to start from

Run each with `anfra query -d anfra_traces '<query>'`.

The commands of the last 24 hours, latest first:

```aql
explore {
  dimensions {
    started_at: anfra_spans.started_at,
    command: anfra_spans.name,
    trace_id: anfra_spans.trace_id,
    status: anfra_spans.status,
  }
  measures {
    ms: anfra_spans | max(anfra_spans.duration_ms),
  }
  filters {
    anfra_spans.is_command == true,
    anfra_spans.started_at > @(24 hours ago),
  }
  sorts {
    started_at DESC,
  }
}
```

One command's whole trace, step by step: put a `trace_id` from the query above in the filter.

```aql
explore {
  dimensions {
    start_time: anfra_spans.start_time,
    service: anfra_spans.service,
    name: anfra_spans.name,
    error_code: anfra_spans.error_code,
  }
  measures {
    ms: anfra_spans | max(anfra_spans.duration_ms),
  }
  filters {
    anfra_spans.trace_id == '<trace_id>',
  }
  sorts {
    start_time ASC,
  }
}
```

The slowest queries of the last 24 hours, by dataset (a SQL query has no dataset):

```aql
explore {
  dimensions {
    dataset: anfra_spans.dataset,
  }
  measures {
    queries: anfra_spans | count(anfra_spans.query_id),
    p95_ms: anfra_spans.p95_ms,
    max_ms: anfra_spans.max_ms,
  }
  filters {
    anfra_spans.query_id is not null,
    anfra_spans.started_at > @(24 hours ago),
  }
  sorts {
    p95_ms DESC,
  }
}
```

The errors of the last 24 hours, by op and code:

```aql
explore {
  dimensions {
    op: anfra_spans.op,
    error_code: anfra_spans.error_code,
  }
  measures {
    errors: anfra_spans | count(anfra_spans.span_id),
  }
  filters {
    anfra_spans.error_code is not null,
    anfra_spans.started_at > @(24 hours ago),
  }
  sorts {
    errors DESC,
  }
}
```
