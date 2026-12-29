// Runs in the app's page before its own code, and gives it the bridge. A Data App's web view gets no
// preload, so it has no bridge.
import { contextBridge, ipcRenderer } from 'electron';
import { channelOf, type Bridge } from '../bridge';

const bridge: Bridge = {
  request: (name, ...input) => ipcRenderer.invoke(channelOf(name), ...input),
};

contextBridge.exposeInMainWorld('anfraDesktop', bridge);
