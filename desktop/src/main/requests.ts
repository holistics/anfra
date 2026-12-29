// Answers the page's requests (src/bridge.ts).
import { BrowserWindow, ipcMain, nativeTheme } from 'electron';
import { channelOf, type RequestName, type Requests } from '../bridge';
import { isAppPage } from './appPage';

type Answers = {
  [Name in RequestName]: (input: Requests[Name]['input']) => Requests[Name]['answer'] | Promise<Requests[Name]['answer']>;
};

const ANSWERS: Answers = {
  // Every page of the app that follows the device then follows this.
  'theme.set': ({ choice }) => { nativeTheme.themeSource = choice; },
};

/** Answers every request. Only a window's own page is answered: any other frame is refused. */
export function answerRequests (): void {
  for (const [name, answer] of Object.entries(ANSWERS)) {
    ipcMain.handle(channelOf(name), (event, input) => {
      const window = BrowserWindow.fromWebContents(event.sender);
      const own = window?.webContents === event.sender && event.senderFrame !== null && isAppPage(event.senderFrame.url);
      if (!own) throw new Error(`${name} isn't a request this page may make`);
      return answer(input);
    });
  }
}
