// Where this page runs, and what it shows there. The browser has the page alone. The desktop app
// shows it in a web view, beside UI of its own that takes the place of some of the page's.
// A component asks for what it draws (`platform.sidebar`), not for where it is, so every difference
// between the platforms is in this table, and a new one has to be answered for each of them.

export interface Platform {
  /** The sidebar, and all that leads to it or to another Data App. Without it the theme is the device's, which the platform sets. */
  sidebar: boolean;
  /** The command palette. Without it the page offers its commands to the platform's own (lib/dataAppCommands.ts). */
  palette: boolean;
}

type PlatformName = 'web' | 'desktop';

const PLATFORMS: Record<PlatformName, Platform> = {
  web: { sidebar: true, palette: true },
  desktop: { sidebar: false, palette: false },
};

/** The platform an address names with `?platform=`: the web, unless it says the desktop app. */
export const platformOf = (search: string): Platform => PLATFORMS[new URLSearchParams(search).get('platform') === 'desktop' ? 'desktop' : 'web'];
