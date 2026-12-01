/**
 * `anomalies`: unusual values in a chart over time. Its frame half pins "Detect anomalies" on each
 * chart whose query is one series over time, judges the series by the detect-anomaly method, and
 * sets annotations the chart draws. Its host half keeps what the frame found for the panel's
 * Anomalies tab, which lists each unusual bucket against its expected range. The tab loads the
 * first time a host shows it.
 */
import { definePlugin, type Plugin } from '../../host/plugin';
import { PLUGIN_VERSION } from '../version';
import setup from 'anfra-sdk:setup/anomalies';
import body from 'anfra-sdk:body/anomalies';
import { checkReport } from './findings';
import { dropState, findingsKey, stateOf } from './state';

export function anomaliesPlugin (): Plugin {
  return definePlugin({
    name: 'anomalies',
    version: PLUGIN_VERSION,
    requires: ['core'],
    host: {
      calls: {
        // What the frame found for a query, or null once its detection is cleared.
        report: {
          frame: true,
          handler: (request, call) => {
            const report = checkReport(request);
            if (call.mount) stateOf(call.mount).report(report);
            return null;
          },
        },
      },
      events: {
        // The app asked for a bucket's details (`showDetails({ at })`): the tab opens at it.
        select: (payload) => {
          const { app, query, at } = (payload ?? {}) as { app?: unknown, query?: unknown, at?: unknown };
          if (!Number.isInteger(app) || (app as number) < 0 || typeof query !== 'string' || typeof at !== 'string' || at.length > 200) return undefined;
          return { app: app as number, query, at };
        },
      },
      mount: (mount) => {
        const state = stateOf(mount);
        const off = [
          mount.onReady(() => state.reset()),
          // The runtime checks a frame's event only while someone listens: the tab's state does.
          mount.on('anomalies.select', ({ app, query, at }: { app: number, query: string, at: string }) => state.select(findingsKey(app, query), at)),
        ];
        return () => {
          off.forEach((stop) => stop());
          dropState(mount);
        };
      },
      tabs: [{
        id: 'details',
        title: 'Anomalies',
        icon: 'anomalies',
        // After `inspect`'s Declaration (50).
        order: 60,
        mount: async (root, context) => (await import('./tab')).default(root, context),
      }],
    },
    frame: { setup, body },
  });
}
