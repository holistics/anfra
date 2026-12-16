import { DataAppError } from '../common/errors';
import type { DatasetDescriptor } from '../common/types';
import type { CoreClient } from './client';
import type { components } from './schema';
import { toSdkError, type ApiErrorBody } from './errors';

type ShowDataset = components['schemas']['ShowDataset'];
type CompileError = components['schemas']['CompileError'];

/**
 * A dataset as the SDK takes it, from `core.show`'s. A dataset and a model are named by their fqn,
 * the name a query uses; a dataset-level dimension is a field of the model it is declared on.
 */
export function toDescriptor (dataset: ShowDataset): DatasetDescriptor {
  return {
    id: dataset.fqn,
    name: dataset.fqn,
    ...(dataset.label ? { label: dataset.label } : {}),
    data_models: (dataset.models ?? []).map((model) => ({
      id: model.fqn,
      name: model.fqn,
      ...(model.label ? { label: model.label } : {}),
      fields: model.fields.map((field) => ({
        name: field.name,
        ...(field.label ? { label: field.label } : {}),
        type: field.type,
        is_custom_measure: field.role === 'measure',
        ...(field.definedInDataset ? { defined_in_dataset: true } : {}),
        ...(field.hidden ? { is_hidden: true } : {}),
        ...(field.role === 'param' ? { is_param: true } : {}),
      })),
    })),
    metrics: (dataset.metrics ?? []).map((metric) => ({
      name: metric.name,
      ...(metric.label ? { label: metric.label } : {}),
      type: metric.type,
    })),
    relationships: (dataset.relationships ?? []).map((relationship) => ({
      ...(relationship.name ? { name: relationship.name } : {}),
      from: relationship.from,
      to: relationship.to,
      type: relationship.type,
      active: relationship.active,
      direction: relationship.direction,
    })),
    // A host that shows the dataset cut down says so; the SDK fills in what's left out.
    ...(dataset.permissions ? { permissions: dataset.permissions } : {}),
  };
}

/**
 * Every dataset of the repo that could be shown in full, by name; and what is wrong in the repo for
 * them (its files that do not compile, a data source it does not configure, a dataset it cannot
 * show in full).
 */
export interface LoadedDatasets {
  datasets: Record<string, DatasetDescriptor>;
  diagnostics: CompileError[];
}

/** What `loadDatasets` may say about the page it loads for. */
export interface LoadDatasetsOptions {
  /**
   * The Data App whose page asks, by its id, as the backend's `dataApp` names it. It's sent as
   * `call_origin.data_app`: where the call started, which never changes what core answers. A host
   * may answer more for it, such as a dataset the reader can't query but the page uses, partial.
   */
  dataApp?: { id: string };
}

/**
 * What a Data App is provisioned with: `core.show` of the repo, which answers every dataset in
 * full. A dataset that cannot be shown in full comes in outline, with a diagnostic saying why: it
 * is left out, rather than failing the rest, as a Data App that does not use it still runs. A
 * dataset a host marks partial is kept even with no models, since the page's queries name it: it
 * has none when the page's filters name none of its fields.
 */
export async function loadDatasets (client: CoreClient, signal?: AbortSignal, options: LoadDatasetsOptions = {}): Promise<LoadedDatasets> {
  const body = options.dataApp ? { call_origin: { data_app: { id: options.dataApp.id } } } : {};
  const { data, error, response } = await client.POST('/core.show', { body, signal });
  if (!data) throw toSdkError(response.status, (error as { error?: ApiErrorBody } | undefined)?.error);
  if (data.object.kind !== 'repo') throw new DataAppError({ code: 'internal_server_error', scope: 'server', message: `core.show answered a ${data.object.kind}, not the repo.` });
  const datasets: Record<string, DatasetDescriptor> = {};
  // A dataset without models is one of two things:
  // 1. A partial dataset (`permissions.read`), as a host shows it to a reader: kept.
  // 2. One that failed to compile, answered with a diagnostic saying why: left out. A host never
  //    marks one partial (`PartialDataset` leaves it out).
  // TODO: core flags failed-to-compile datasets explicitly (e.g. `compile_failed: true`), then
  // check for that flag rather than for missing models.
  data.object.datasets
    .filter((d) => d.models || d.permissions?.read === 'partial')
    .forEach((d) => { datasets[d.fqn] = toDescriptor(d); });
  return { datasets, diagnostics: data.diagnostics };
}
