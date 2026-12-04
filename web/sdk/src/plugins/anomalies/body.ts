// `anomalies`' frame body, built as its own script (`anfra-sdk:body/anomalies`), which a frame runs
// the first time a reader opens the panel:
// - the panel (./panel.ts), with its Details (./explainView.ts) and Query & data (./queryView.ts)
//   tabs and its Method & limitations side panel (./methodView.ts);
// - "Choose fields to break down by" (./fieldPicker.ts), the modal Break down opens.
// Framework-free DOM on the host's `--anfra-*` tokens; the charts are plain SVG.
import { fieldPicker } from './fieldPicker';
import { drawPanel } from './panel';

export default {
  panel: drawPanel, fieldPicker,
};
