// The Claude Code the app runs: its ACP adapter's release, which holds the adapter and the claude program
// it starts. Pinned, so that every user of an app version has the one it was tested with.
import type { AgentRelease } from './agentInstall';

const VERSION = '0.119.2';
const DOWNLOADS = `https://github.com/agentclientprotocol/claude-agent-acp/releases/download/v${VERSION}`;

// The sizes and checksums GitHub gives for the release's files.
const ARCHIVES: Record<string, { file: string, bytes: number, sha256: string }> = {
  'darwin-arm64': { file: 'claude-agent-acp-darwin-arm64.zip', bytes: 226_015_072, sha256: '0a17566de066e66845f328516ac9aa0bb9831c9abc3232efdf8762359d4ef294' },
  'darwin-x64': { file: 'claude-agent-acp-darwin-x64.zip', bytes: 230_904_803, sha256: 'f6fe77f61ccb7c2e723fcd554c1c244cdce3332d2817c32ccbc7a6eb61d52021' },
  'linux-arm64': { file: 'claude-agent-acp-linux-arm64.tar.gz', bytes: 243_112_545, sha256: 'aabd21e155e23adcc9ee79eb832ea5da3f7a5abf163638472b762c7c2a47cf64' },
  'linux-x64': { file: 'claude-agent-acp-linux-x64.tar.gz', bytes: 244_059_212, sha256: 'ab2a823c1f5d6c724b2fdea075ee8c7998f4a0507357d574c94f01cd71d36979' },
};

/** The release for this computer. */
export function claudeCodeRelease (system = `${process.platform}-${process.arch}`): AgentRelease {
  const archive = ARCHIVES[system];
  if (!archive) throw new Error(`anfra Desktop has no Claude Code for ${system}`);
  const { file, bytes, sha256 } = archive;
  return { name: 'claude-code', version: VERSION, program: 'claude-agent-acp', url: `${DOWNLOADS}/${file}`, bytes, sha256 };
}
