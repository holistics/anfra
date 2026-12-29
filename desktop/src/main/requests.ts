// Answers the page's requests (src/bridge.ts).
import { BrowserWindow, ipcMain, nativeTheme } from 'electron';
import { channelOf, type RequestName, type Requests } from '../bridge';
import { isAppPage } from './appPage';
import { ProjectWindow } from './projectWindow';
import type { StartWindow } from './startWindow';
import type { Windows } from './windows';

type Answers<Window, Name extends RequestName> = {
  [Each in Name]: (window: Window, input: Requests[Each]['input']) => Requests[Each]['answer'] | Promise<Requests[Each]['answer']>;
};

/** The requests that the start window's page may make too. */
type SharedName = 'window.state' | 'project.new' | 'project.choose' | 'project.open' | 'theme.set';

const sharedAnswers = (windows: Windows): Answers<StartWindow | ProjectWindow, SharedName> => ({
  'window.state': (window) => window.state,
  'project.new': ({ window }, kind) => windows.newProject(kind, window),
  'project.choose': ({ window }) => windows.chooseProject(window),
  'project.open': (_window, { dir }) => windows.openProject(dir),
  // Every page of the app that follows the device then follows this.
  'theme.set': (_window, { choice }) => { nativeTheme.themeSource = choice; },
});

const projectAnswers = (windows: Windows): Answers<ProjectWindow, Exclude<RequestName, SharedName>> => ({
  'project.others': (window) => window.otherProjects(),
  'project.retry': (window) => window.retry(),
  'project.close': (window) => windows.closeProject(window),
  'dataApp.open': (window, input) => window.openDataApp(input.path),
  'dataApp.place': (window, { area }) => window.placeDataApp(area),
});

/** Answers every request. Only a window's own page is answered: any other frame is refused. */
export function answerRequests (windows: Windows): void {
  const answerIn = <Window extends StartWindow | ProjectWindow>(
    answers: Record<string, (window: Window, input: never) => unknown>,
    windowOf: (window: BrowserWindow | null) => Window | undefined,
  ) => {
    for (const [name, answer] of Object.entries(answers)) {
      ipcMain.handle(channelOf(name), (event, input) => {
        const window = windowOf(BrowserWindow.fromWebContents(event.sender));
        const own = window?.window.webContents === event.sender && event.senderFrame !== null && isAppPage(event.senderFrame.url);
        if (!own) throw new Error(`${name} isn't a request this page may make`);
        return answer(window, input as never);
      });
    }
  };
  answerIn(sharedAnswers(windows), (window) => windows.of(window));
  answerIn(projectAnswers(windows), (window) => ProjectWindow.of(window));
}
