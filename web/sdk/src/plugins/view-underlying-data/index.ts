/**
 * `view-underlying-data`: "View underlying data" on a chart point's menu (`query.menu`), a modal
 * listing the rows of the model behind the point. Its queries are `core`'s and its
 * download `export`'s. The app doesn't declare them, so the host half makes them, as exploratory
 * queries: only a host half can. The modal's view is the frame body, so frames
 * whose readers never open it don't carry it.
 */
import type { BackendExportRequest, BackendQueryRequest } from '../../common/types';
import { definePlugin, type Plugin } from '../../host/plugin';
import { PLUGIN_VERSION } from '../version';
import setup from 'anfra-sdk:setup/view-underlying-data';
import body from 'anfra-sdk:body/view-underlying-data';

export function viewUnderlyingDataPlugin (): Plugin {
  return definePlugin({
    name: 'view-underlying-data',
    version: PLUGIN_VERSION,
    requires: ['core'],
    host: {
      calls: {
        /** A page of the rows behind a point. */
        fetchRows: {
          frame: true,
          handler: (request: BackendQueryRequest, { call, signal }) => call('core.submitQuery', request, { signal, exploratory: true }),
        },
        /** All of them, as a file. The frame half offers it only when `export` is installed. */
        download: {
          frame: true,
          handler: (request: BackendExportRequest, { call, signal }) => call('export.query', request, { signal, exploratory: true }),
        },
      },
    },
    frame: { setup, body },
  });
}
