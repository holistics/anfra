/**
 * `anomalies`: unusual values in a chart over time. Its frame half gives each query whose result
 * is one series over time `query.anomalies`, judges the series by the detect-anomaly method, sets
 * annotations the chart draws, and shows what it found in a panel beside the chart, a popover in
 * the frame's plugin layer. Its host half only keeps the reader's picks of fields to break a change
 * down by, in the host page's storage, since a Data App's frame has none.
 */
import { definePlugin, type Plugin } from '../../host/plugin';
import { PLUGIN_VERSION } from '../version';
import setup from 'anfra-sdk:setup/anomalies';
import body from 'anfra-sdk:body/anomalies';
import { invalidRequest } from '../../common/errors';
import { loadPicks, savePicks } from './state';

/** The most fields a reader's picks keep, and the longest name of a dataset or a field. */
const MAX_PICKS = 50;
const MAX_NAME = 200;

const hostWindow = (): Window | undefined => (typeof window === 'undefined' ? undefined : window);

export function anomaliesPlugin (): Plugin {
  return definePlugin({
    name: 'anomalies',
    version: PLUGIN_VERSION,
    requires: ['core'],
    host: {
      calls: {
        // The reader's picks for a dataset, `{ dataset }`; with `fields`, kept first. Answers the picks kept.
        picks: {
          frame: true,
          handler: (request) => {
            const { dataset, fields } = (request ?? {}) as { dataset?: unknown, fields?: unknown };
            if (typeof dataset !== 'string' || !dataset || dataset.length > MAX_NAME) {
              throw invalidRequest('anomalies.picks needs dataset, the name of the dataset the fields are in.');
            }
            if (fields !== undefined) {
              if (!Array.isArray(fields) || fields.length > MAX_PICKS || !fields.every((field) => typeof field === 'string' && field.length <= MAX_NAME)) {
                throw invalidRequest(`anomalies.picks needs fields as a list of at most ${MAX_PICKS} field names, as model.field.`);
              }
              savePicks(hostWindow(), dataset, fields as string[]);
            }
            return loadPicks(hostWindow(), dataset);
          },
        },
      },
    },
    frame: { setup, body },
  });
}
