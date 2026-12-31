// `anomalies`' frame body, built as its own script (`anfra-sdk:body/anomalies`), which a frame runs
// the first time a reader opens the panel: the panel (./panel.ts), with its Details
// (./explainView.ts) and Query & data (./queryView.ts) tabs, its Method & limitations side panel
// (./methodView.ts), and the field picker Break down opens under its button (./fieldPicker.ts).
// Framework-free DOM on the host's `--anfra-*` tokens; the charts are plain SVG.
import { drawPanel } from './panel';

export default {
  panel: drawPanel,
};
