/**
 * `breakdown`: `query.breakdown`, which a definition's own "Break down" button opens, the same on a
 * point's menu and a block's, a popover where the reader swaps a field the query groups by for another, adds or removes
 * one where the chart's slots allow it, and steps back through what they changed. Frame-only: each
 * change is the query's own `update` and run, through `core`. Nothing is saved. The popover is the
 * frame body, sent to a frame once its reader opens it. See docs/designs/breakdown.md.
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
