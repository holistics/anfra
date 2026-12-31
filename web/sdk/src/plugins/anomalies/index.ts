/**
 * `anomalies`: unusual values in a chart over time. Its frame half gives each query whose result
 * is one series over time `query.anomalies`, judges the series by the detect-anomaly method, sets
 * annotations the chart draws, and shows what it found in a panel beside the chart, a popover in
 * the frame's plugin layer. Its host half makes the queries of a check and a breakdown, as
 * exploratory queries, since the app doesn't declare them and only a host half can.
 */
import type { BackendQueryRequest } from '../../common/types';
import { definePlugin, type Plugin } from '../../host/plugin';
import { PLUGIN_VERSION } from '../version';
import setup from 'anfra-sdk:setup/anomalies';
import body from 'anfra-sdk:body/anomalies';

export function anomaliesPlugin (): Plugin {
  return definePlugin({
    name: 'anomalies',
    version: PLUGIN_VERSION,
    requires: ['core'],
    host: {
      calls: {
        /** A check's query, or a breakdown's for one field. */
        runQuery: {
          frame: true,
          handler: (request: BackendQueryRequest, { call, signal }) => call('core.submitQuery', request, { signal, exploratory: true }),
        },
      },
    },
    frame: { setup, body },
  });
}
