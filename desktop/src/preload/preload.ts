// Runs in the app's page before its own code, and gives it the bridge. A Data App's web view gets no
// preload, so it has no bridge.
import { contextBridge, ipcRenderer, type IpcRendererEvent } from 'electron';
import { channelOf, type Bridge } from '../bridge';

const bridge: Bridge = {
  request: (name, ...input) => ipcRenderer.invoke(channelOf(name), ...input).catch((err: Error) => {
    // The main process's own message, without what Electron puts before it.
    throw new Error(err.message.replace(/^Error invoking remote method '[^']*': (\w*Error: )?/, ''));
  }),
  on: (name, listen) => {
    // The page gets the event's data only, never Electron's event, which holds the IPC itself.
    const listener = (_event: IpcRendererEvent, data: Parameters<typeof listen>[0]) => listen(data);
    ipcRenderer.on(channelOf(name), listener);
    return () => { ipcRenderer.off(channelOf(name), listener); };
  },
};

contextBridge.exposeInMainWorld('anfraDesktop', bridge);
