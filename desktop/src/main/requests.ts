// Answers the page's requests (src/bridge.ts).
import { BrowserWindow, ipcMain } from 'electron';
import { channelOf, type RequestName, type Requests } from '../bridge';
import { isAppPage } from './appPage';
import { ProjectWindow } from './projectWindow';

type Answers = {
  [Name in RequestName]: (window: ProjectWindow, input: Requests[Name]['input']) => Requests[Name]['answer'] | Promise<Requests[Name]['answer']>;
};

const answers: Answers = {
  'window.state': (window) => window.state,
  'project.choose': (window) => window.choose(),
  'project.open': (window, { dir }) => window.openProject(dir),
  'project.trust': (window) => window.trustProject(),
  'project.retry': (window) => window.retry(),
  'project.close': (window) => window.closeProject(),
};

/** Answers every request. Only a window's own page is answered: any other frame is refused. */
export function answerRequests (): void {
  for (const [name, answer] of Object.entries(answers)) {
    ipcMain.handle(channelOf(name), (event, input) => {
      const window = ProjectWindow.of(BrowserWindow.fromWebContents(event.sender));
      const own = window?.window.webContents === event.sender && event.senderFrame !== null && isAppPage(event.senderFrame.url);
      if (!own) throw new Error(`${name} is only for the app's own page`);
      return answer(window, input as never);
    });
  }
}
