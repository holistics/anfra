/**
 * `breakdown`: "Break down" on the chart under the pointer, on a point's menu and on a block's, a
 * popover where the reader swaps a field the query groups by for another, adds or removes
 * one where the chart's slots allow it, and steps back through what they changed,
 * and a tag on the chart that says so. Frame-only: each change is the query's own `update` and run,
 * through `core`. Nothing is saved. The popover, the button and the tag are the frame body, sent
 * to a frame once its reader points at a chart they can break down. See docs/designs/breakdown.md.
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
