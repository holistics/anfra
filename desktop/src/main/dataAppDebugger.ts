// Runs commands of the Chrome DevTools Protocol (CDP) in one Data App, for the agent that builds it. Its
// view's connection can reach every page of Electron, the app's own with the bridge too, so only the
// commands named here run.
import type { Debugger } from 'electron';

export interface CdpCommand { method: string, params?: Record<string, unknown> }

/** Why a command didn't run, or gave no result, in words the agent can act on. */
export class CdpError extends Error {}

/** Commands for the view's whole page, which holds the Data App in a frame: a picture, its size, the mouse and the keys. */
const PAGE_COMMANDS = [
  'Page.captureScreenshot', 'Page.getLayoutMetrics', 'Page.reload',
  // Not dispatchDragEvent, which drops any file of the machine into the page.
  'Input.dispatchKeyEvent', 'Input.dispatchMouseEvent', 'Input.dispatchTouchEvent', 'Input.insertText',
  'Emulation.clearDeviceMetricsOverride', 'Emulation.setDeviceMetricsOverride', 'Emulation.setEmulatedMedia',
];

/** Commands for the Data App's own document. */
const DOCUMENT_COMMANDS = [
  'Runtime.callFunctionOn', 'Runtime.evaluate', 'Runtime.getProperties',
  // Not setFileInputFiles, which puts any file of the machine in the page.
  'DOM.describeNode', 'DOM.disable', 'DOM.enable', 'DOM.focus', 'DOM.getAttributes', 'DOM.getBoxModel', 'DOM.getDocument',
  'DOM.getOuterHTML', 'DOM.querySelector', 'DOM.querySelectorAll', 'DOM.resolveNode', 'DOM.scrollIntoViewIfNeeded',
  'CSS.disable', 'CSS.enable', 'CSS.forcePseudoState', 'CSS.getComputedStyleForNode', 'CSS.getMatchedStylesForNode',
  'Accessibility.getFullAXTree', 'Accessibility.queryAXTree',
  'Performance.disable', 'Performance.enable', 'Performance.getMetrics',
  'Emulation.setLocaleOverride', 'Emulation.setTimezoneOverride',
];

const CTRL_OR_META = 2 | 4;
const INSERT_KEY = 45;
const FRAME_TIMEOUT_MS = 10_000;
const COMMAND_TIMEOUT_MS = 30_000;

export class DataAppDebugger {
  /** The sessions of the page's frames, oldest first. While the Data App reloads, there can be two or none. */
  private frames: string[] = [];

  constructor (private readonly page: Debugger) {
    page.on('message', (_event, method, params) => {
      if (method === 'Target.attachedToTarget' && params.targetInfo.type === 'iframe') this.frames.push(params.sessionId);
      if (method === 'Target.detachedFromTarget') this.frames = this.frames.filter((frame) => frame !== params.sessionId);
    });
    page.on('detach', () => { this.frames = []; });
  }

  /** Runs the command, and answers its result. */
  async run ({ method, params = {} }: CdpCommand): Promise<object> {
    const refusal = refusalOf(method, params);
    if (refusal) throw new CdpError(refusal);
    if (!this.page.isAttached()) {
      this.page.attach('1.3');
      // From here on, the page tells of each frame it has.
      await this.page.sendCommand('Target.setAutoAttach', { autoAttach: true, waitForDebuggerOnStart: false, flatten: true });
    }
    if (method === 'Page.reload') {
      this.frames = []; // the next command waits for the new one
      return this.answerTo(method, {}); // no parameters: one is a script to run in every frame
    }
    return this.answerTo(method, params, PAGE_COMMANDS.includes(method) ? undefined : await this.dataAppFrame());
  }

  /** Lets go of the Data App, which undoes the size, theme, time zone and language the commands gave it. */
  release (): void {
    if (this.page.isAttached()) this.page.detach();
  }

  private async answerTo (method: string, params: object, frame?: string): Promise<object> {
    let timer: NodeJS.Timeout | undefined;
    const timeout = new Promise<never>((_resolve, reject) => {
      timer = setTimeout(() => reject(new CdpError(method === 'Page.captureScreenshot'
        ? 'The Data App couldn\'t be pictured, maybe because the app\'s window is minimized. Other commands still work.'
        : `${method} didn't finish in ${COMMAND_TIMEOUT_MS / 1_000} seconds. A script of the Data App, or of yours, may never end.`)), COMMAND_TIMEOUT_MS);
    });
    try {
      return await Promise.race([this.page.sendCommand(method, params, frame), timeout]);
    } catch (err) {
      throw err instanceof CdpError ? err : new CdpError(`${method} failed: ${(err as Error).message}`);
    } finally {
      clearTimeout(timer);
    }
  }

  private async dataAppFrame (): Promise<string> {
    for (const deadline = Date.now() + FRAME_TIMEOUT_MS; !this.frames.length && Date.now() < deadline;) {
      await new Promise((resolve) => { setTimeout(resolve, 50); });
    }
    if (!this.frames.length) throw new CdpError("The page doesn't show the Data App now. Take a screenshot to see what it shows instead.");
    return this.frames[0];
  }
}

/** Why the command may not run, or undefined when it may. */
function refusalOf (method: string, params: Record<string, unknown>): string | undefined {
  if (!PAGE_COMMANDS.includes(method) && !DOCUMENT_COMMANDS.includes(method)) {
    return `${method} isn't allowed here. Allowed: ${[...PAGE_COMMANDS, ...DOCUMENT_COMMANDS].join(', ')}.`;
  }
  // These can paste what the user last copied, wherever they copied it.
  if (method === 'Input.dispatchKeyEvent'
    && (params.commands !== undefined || Number(params.modifiers ?? 0) & CTRL_OR_META || Number(params.windowsVirtualKeyCode) === INSERT_KEY)) {
    return "Keys with Ctrl or Cmd, the Insert key, and editing commands aren't allowed here, because they can paste what the user copied. To type text, use Input.insertText.";
  }
  return undefined;
}
