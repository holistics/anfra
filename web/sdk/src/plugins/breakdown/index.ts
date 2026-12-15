/**
 * `breakdown`: "Break down" on a chart point's menu and on a block's, a popover where the reader
 * changes the dimensions a query groups by (swaps one for another field, adds one, removes one) and
 * steps back through what they changed. Frame-only: each change is the query's own `update` and run,
 * through `core`. Nothing is saved. The popover's view is the frame body, so frames whose readers
 * never open it don't carry it. See docs/designs/breakdown.md.
 */
import { definePlugin, type Plugin } from '../../host/plugin';
import { PLUGIN_VERSION } from '../version';
import setup from 'anfra-sdk:setup/breakdown';
import body from 'anfra-sdk:body/breakdown';

export function breakdownPlugin (): Plugin {
  return definePlugin({
    name: 'breakdown',
    version: PLUGIN_VERSION,
    requires: ['core'],
    frame: { setup, body },
  });
}
