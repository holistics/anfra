// The MCP server the app offers the agent in each chat, over their ACP connection: one tool, which runs CDP
// commands in the chat's Data App.
import { fromMcpServer } from '@agentclientprotocol/sdk/experimental/mcp-server';
import { McpServer, type CallToolResult } from '@modelcontextprotocol/server';
import * as z from 'zod/v4';
import type { CdpCommand } from './dataAppDebugger';

export const CDP_SERVER_NAME = 'data-app';

// Claude Code reads this at the start of a chat, but the tool's description only when it looks for a tool.
const INSTRUCTIONS = "This chat is in anfra Desktop, which shows the chat's Data App beside it. Use the `cdp` tool to see the Data App and try it, instead of opening a browser. You don't need to ask the user first.";

const DESCRIPTION = `Sends one Chrome DevTools Protocol (CDP) command to the Data App open beside this chat, and returns its result. Use it to check the Data App after you build or change it, or when the user asks about what they see: take a screenshot, read the page, try its controls. Use it instead of opening a browser.

The Data App is the user's own open tab, so they see what you do in it. Set back each filter or control you change. The size, theme, time zone and language you set are undone when your turn ends.

Commands act on the Data App's own document, so \`document\` in \`Runtime.evaluate\` is the Data App's. \`Page\` and \`Input\` commands act on the whole tab, which has a header above the Data App: their x and y count from the tab's top left corner, as in a screenshot. \`Page.captureScreenshot\` returns a picture. CDP events aren't returned: read the Data App's errors with \`anfra logs --event app\`.

Commands that can reach past the Data App, such as \`Page.navigate\` and \`Target.attachToTarget\`, are refused.`;

/** What a result may hold, in characters: about the text Claude Code takes, and less than the 1 MB its adapter may cut off. */
const TEXT_LIMIT = 100_000;
const PICTURE_LIMIT = 900_000;

/** `run` runs a command in the chat's Data App. */
export const cdpServer = (run: (command: CdpCommand) => Promise<object>) => fromMcpServer(() => {
  const server = new McpServer({ name: CDP_SERVER_NAME, version: '1.0.0' }, { instructions: INSTRUCTIONS });
  server.registerTool('cdp', {
    description: DESCRIPTION,
    inputSchema: z.object({
      method: z.string().describe('The CDP command, such as `Runtime.evaluate`.'),
      params: z.record(z.string(), z.unknown()).optional()
        .describe('The command\'s parameters, as CDP defines them, such as `{"expression": "document.title", "returnByValue": true}`. Leave out for a command that needs none.'),
    }),
  }, async (command) => {
    try {
      return resultOf(command, await run(command));
    } catch (err) {
      return problem((err as Error).message);
    }
  });
  return server;
});

function resultOf ({ method, params }: CdpCommand, result: object): CallToolResult {
  if (method === 'Page.captureScreenshot' && 'data' in result) {
    const data = String(result.data);
    if (data.length > PICTURE_LIMIT) return problem('The picture is too large. Take it as `{"format": "jpeg", "quality": 70}`, or only a part of it with `clip`.');
    return { content: [{ type: 'image', data, mimeType: `image/${params?.format ?? 'png'}` }] };
  }
  const text = JSON.stringify(result);
  if (text.length <= TEXT_LIMIT) return { content: [{ type: 'text', text }] };
  return { content: [{ type: 'text', text: `${text.slice(0, TEXT_LIMIT)}\n\nCut here: the first ${TEXT_LIMIT} of ${text.length} characters. Ask for a smaller part to see the rest.` }] };
}

const problem = (text: string): CallToolResult => ({ isError: true, content: [{ type: 'text', text }] });
