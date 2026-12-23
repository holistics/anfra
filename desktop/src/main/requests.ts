// Answers the page's requests (src/bridge.ts).
import { ipcMain, type BrowserWindow } from 'electron';
import { requestChannel, type RequestName, type Requests } from '../bridge';
import { isAppPage } from './appPage';
import { windowOf } from './windows';

/** Answers a request with `answer`. Only the app's own page is answered: any other frame is refused. */
export function onRequest<Name extends RequestName> (
  name: Name,
  answer: (input: Requests[Name]['input'], window: BrowserWindow) => Requests[Name]['answer'] | Promise<Requests[Name]['answer']>,
): void {
  ipcMain.handle(requestChannel(name), (event, input) => {
    const window = windowOf(event.sender);
    if (!window || !event.senderFrame || !isAppPage(event.senderFrame.url)) throw new Error(`${name} is only for the app's own page`);
    return answer(input, window);
  });
}
