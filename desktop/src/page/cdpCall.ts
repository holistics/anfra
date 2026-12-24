// The agent's calls of the app's own tool, `cdp`, in the user's words: the tool takes commands of the Chrome
// DevTools Protocol, which say little to most users.
import type { ToolCallUpdate } from '@agentclientprotocol/sdk';

/** By the command's name, or its first part for the rest. */
const TITLES: Record<string, string> = {
  'Page.captureScreenshot': 'Take a picture of the Data App',
  'Page.reload': 'Reload the Data App',
  'Emulation.setDeviceMetricsOverride': 'Resize the Data App',
  'Emulation.clearDeviceMetricsOverride': 'Resize the Data App',
  'Emulation.setEmulatedMedia': "Change the Data App's theme",
  'Emulation.setTimezoneOverride': "Change the Data App's time zone",
  'Emulation.setLocaleOverride': "Change the Data App's language",
  Input: 'Click or type in the Data App',
  Runtime: 'Run a script in the Data App',
};

/** What a call of the tool does, in words and in code, or undefined when the update isn't about one or doesn't say. */
export function cdpCallOf ({ title, rawInput, _meta }: ToolCallUpdate): { title: string, code: string } | undefined {
  const tool = (_meta?.claudeCode as { toolName?: string } | undefined)?.toolName;
  if (tool !== 'mcp__data-app__cdp' && title !== 'data-app: cdp') return undefined;
  const { method, params } = (rawInput ?? {}) as { method?: string, params?: Record<string, unknown> };
  if (!method) return title ? { title: 'Look at the Data App', code: '' } : undefined;
  return {
    title: TITLES[method] ?? TITLES[method.split('.')[0]] ?? 'Look at the Data App',
    code: method === 'Runtime.evaluate' && params?.expression ? String(params.expression) : [method, params && JSON.stringify(params, null, 2)].filter(Boolean).join(' '),
  };
}
