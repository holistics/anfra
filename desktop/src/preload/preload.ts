// Runs in the app's page before its own code, and gives it the bridge. A Data App's web view gets no
// preload, so it has no bridge.
import { contextBridge, ipcRenderer } from 'electron';
import { requestChannel, type Bridge } from '../bridge';

const bridge: Bridge = {
  request: (name, input) => ipcRenderer.invoke(requestChannel(name), input),
};

contextBridge.exposeInMainWorld('anfraDesktop', bridge);
