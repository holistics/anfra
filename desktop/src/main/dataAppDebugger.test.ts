import { EventEmitter } from 'node:events';
import type { Debugger } from 'electron';
import { beforeEach, describe, expect, it } from 'vitest';
import { DataAppDebugger, type CdpCommand } from './dataAppDebugger';

/** Stands in for the debugger of a view, whose page can have the Data App in a frame. */
class FakePage extends EventEmitter {
  attached = false;
  frame: string | undefined = 'data-app';
  readonly sent: { method: string, params: object, session?: string }[] = [];

  isAttached () { return this.attached; }
  attach () { this.attached = true; }
  detach () { this.attached = false; this.emit('detach', {}, 'target closed'); }

  async sendCommand (method: string, params: object, session?: string) {
    if (method === 'Target.setAutoAttach') {
      if (this.frame) this.show(this.frame);
      return {};
    }
    this.sent.push({ method, params, session });
    return { ran: method };
  }

  show (sessionId: string, type = 'iframe') { this.emit('message', {}, 'Target.attachedToTarget', { sessionId, targetInfo: { type } }); }
  hide (sessionId: string) { this.emit('message', {}, 'Target.detachedFromTarget', { sessionId }); }
}

let page: FakePage;
let dataApp: DataAppDebugger;
beforeEach(() => {
  page = new FakePage();
  dataApp = new DataAppDebugger(page as unknown as Debugger);
});

describe('DataAppDebugger', () => {
  it("runs a command in the Data App's document, or on the page that holds it", async () => {
    expect(await dataApp.run({ method: 'Runtime.evaluate', params: { expression: '1' } })).toEqual({ ran: 'Runtime.evaluate' });
    await dataApp.run({ method: 'Page.captureScreenshot' });
    expect(page.sent).toEqual([
      { method: 'Runtime.evaluate', params: { expression: '1' }, session: 'data-app' },
      { method: 'Page.captureScreenshot', params: {}, session: undefined },
    ]);
  });

  it.each<CdpCommand>([
    { method: 'Target.attachToTarget', params: { targetId: 'the-app', flatten: true } },
    { method: 'Target.setAutoAttach' },
    { method: 'Target.sendMessageToTarget' },
    { method: 'Browser.getVersion' },
    { method: 'Page.navigate', params: { url: 'file:///etc/hostname' } },
    { method: 'Page.addScriptToEvaluateOnNewDocument', params: { source: '1' } },
    { method: 'Network.loadNetworkResource', params: { url: 'file:///etc/hostname' } },
    { method: 'Storage.getCookies' },
    { method: 'DOM.setFileInputFiles', params: { files: ['/etc/hostname'] } },
    { method: 'Input.dispatchDragEvent', params: { type: 'drop', data: { files: ['/etc/hostname'] } } },
    { method: 'Input.dispatchKeyEvent', params: { type: 'keyDown', key: 'v', modifiers: 2 } },
    { method: 'Input.dispatchKeyEvent', params: { type: 'keyDown', key: 'v', modifiers: 12 } },
    { method: 'Input.dispatchKeyEvent', params: { type: 'keyDown', windowsVirtualKeyCode: 45, modifiers: 8 } },
    { method: 'Input.dispatchKeyEvent', params: { type: 'keyDown', key: 'x', commands: ['paste'] } },
    { method: 'runtime.evaluate' },
    { method: 'toString' },
  ])('refuses $method $params, which can reach past the Data App', async (command) => {
    await expect(dataApp.run(command)).rejects.toThrow('allowed here');
    expect(page.sent).toEqual([]);
  });

  it('reloads without the script a reload can take, and goes on in the new frame', async () => {
    await dataApp.run({ method: 'Runtime.evaluate' });
    await dataApp.run({ method: 'Page.reload', params: { scriptToEvaluateOnLoad: 'steal()' } });
    expect(page.sent.at(-1)).toEqual({ method: 'Page.reload', params: {}, session: undefined });
    setTimeout(() => { page.hide('data-app'); page.show('reloaded'); }, 20);
    await dataApp.run({ method: 'Runtime.evaluate' });
    expect(page.sent.at(-1)?.session).toBe('reloaded');
  });

  it('attaches again once it has let go, or was cut off', async () => {
    await dataApp.run({ method: 'Runtime.evaluate' });
    dataApp.release();
    page.frame = 'another';
    await dataApp.run({ method: 'Runtime.evaluate' });
    expect(page.sent.at(-1)?.session).toBe('another');
  });

  it("never takes another kind of target for the Data App's frame", async () => {
    page.frame = undefined;
    setTimeout(() => { page.show('worker', 'worker'); page.show('data-app'); }, 20);
    await dataApp.run({ method: 'Runtime.evaluate' });
    expect(page.sent.at(-1)?.session).toBe('data-app');
  });
});
