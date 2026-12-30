import {
  afterEach, beforeAll, describe, expect, it, vi,
} from 'vitest';
import {
  h, nextTick, ref, type Component,
} from 'vue';
import { TooltipProvider } from '@/components/ui/tooltip';
import SidebarPanel from '@/components/shell/SidebarPanel.vue';
import type { Card } from '@/lib/releaseNotes';
import type { UpdateState } from '@/lib/update';
import type { Release } from '@/lib/server';
import { mount as mountBare, unmountAll } from '@/test/mount';
import ReleaseCard from './ReleaseCard.vue';
import ReleaseNotesDialog from './ReleaseNotesDialog.vue';
import ReleaseView from './ReleaseView.vue';
import UpdateButton from './UpdateButton.vue';

afterEach(unmountAll);

beforeAll(() => {
  // jsdom has no ResizeObserver for a tooltip's arrow, nor a pane to scroll.
  globalThis.ResizeObserver ??= class { observe () {} unobserve () {} disconnect () {} } as unknown as typeof ResizeObserver;
  HTMLElement.prototype.scrollTo ??= () => {};
  window.matchMedia ??= (() => ({ matches: false, addEventListener () {}, removeEventListener () {} })) as unknown as typeof window.matchMedia;
});

/** Mounts inside a TooltipProvider, as App mounts the shell. */
const mount = (component: Component, props: Record<string, unknown> = {}) => mountBare(TooltipProvider, {}, () => h(component, props));

const settle = async (): Promise<void> => {
  for (let i = 0; i < 4; i++) {
    await new Promise((resolve) => { setTimeout(resolve, 0); });
    await nextTick();
  }
};

const release = (version: string, date: string, changes: Release['changes'] = []): Release => ({
  version, date, url: `https://github.com/holistics/anfra/releases/tag/v${version}`, changes, new: false, running: false,
});

describe('ReleaseCard', () => {
  it('offers an update with the versions it goes between, in mono, and the changelog for its notes', async () => {
    const { host } = await mount(ReleaseCard, {
      card: {
        kind: 'update', from: '0.21.0', to: '0.24.0', changelogUrl: 'https://github.com/holistics/anfra/releases',
      },
    });
    const card = host.querySelector('[data-testid="release-card"]')!;
    expect(card.textContent).toContain('Update available');
    const versions = host.querySelector('[data-testid="release-card-versions"]')!;
    expect(versions.textContent!.trim()).toBe('v0.21.0 → v0.24.0');
    expect(versions.className).toContain('font-mono');
    const changelog = host.querySelector<HTMLAnchorElement>('[data-testid="release-card-changelog"]')!;
    expect(changelog.href).toBe('https://github.com/holistics/anfra/releases');
    expect(changelog.target).toBe('_blank');
    expect(host.querySelector('[data-testid="release-card-open"]')).toBeNull();
  });

  it('says what it was updated to, opens its notes, and has a labelled ×', async () => {
    const onDismiss = vi.fn();
    const onOpen = vi.fn();
    const { host } = await mount(ReleaseCard, { card: { kind: 'updated', version: '0.24.0' }, onDismiss, onOpen });
    expect(host.textContent).toContain('Updated to v0.24.0');
    host.querySelector<HTMLButtonElement>('[data-testid="release-card-open"]')!.click();
    expect(onOpen).toHaveBeenCalledOnce();
    expect(host.querySelector('[data-testid="release-card-changelog"]')).toBeNull();
    expect(host.querySelector('[data-testid="release-card-versions"]')).toBeNull();
    const dismiss = host.querySelector<HTMLButtonElement>('[data-testid="release-card-dismiss"]')!;
    expect(dismiss.getAttribute('aria-label')).toBe('Dismiss');
    expect(dismiss.hasAttribute('title')).toBe(false);
    dismiss.click();
    expect(onDismiss).toHaveBeenCalledOnce();
  });
});

describe('SidebarPanel', () => {
  const props = {
    entries: [], loaded: true, collapsed: new Set<string>(), health: 'up', themeChoice: 'system', theme: 'light',
  };

  it('moves the focus to the help menu when the card it was in goes', async () => {
    const card = ref<Card>();
    card.value = { kind: 'updated', version: '0.24.0' };
    const { host } = await mountBare(TooltipProvider, {}, () => h(SidebarPanel as Component, {
      ...props, card: card.value, onDismissCard: () => { card.value = undefined; },
    }));
    host.querySelector<HTMLButtonElement>('[data-testid="release-card-dismiss"]')!.focus();
    host.querySelector<HTMLButtonElement>('[data-testid="release-card-dismiss"]')!.click();
    await settle();
    expect(document.activeElement?.getAttribute('data-testid')).toBe('help-menu');
  });

  it('lists the help links, and What\'s new with its unread dot, under the ? button', async () => {
    const onOpenNotes = vi.fn();
    const { host } = await mount(SidebarPanel, { ...props, unread: true, onOpenNotes });
    const button = host.querySelector<HTMLButtonElement>('[data-testid="help-menu"]')!;
    expect(button.getAttribute('aria-label')).toBe("Help and what's new");
    button.click();
    await settle();
    const menu = document.querySelector('[data-testid="help-options"]')!;
    const links = [...menu.querySelectorAll('a')];
    expect(links.map((a) => a.textContent!.trim())).toEqual(['Documentation', 'Roadmap', 'Community forum']);
    expect(links.every((a) => a.target === '_blank')).toBe(true);
    const whatsNew = menu.querySelector<HTMLElement>('[data-testid="whats-new"]')!;
    expect(whatsNew.querySelector('[data-testid="unread-dot"]')).not.toBeNull();
    expect(whatsNew.textContent).toContain(', unread');
    whatsNew.click();
    await settle();
    expect(onOpenNotes).toHaveBeenCalledOnce();
  });
});

describe('ReleaseView', () => {
  it("shows a release's changes under their kinds, breaking first, with no commits", async () => {
    const { host } = await mount(ReleaseView, {
      release: release('0.24.0', '2026-12-02', [
        { kind: 'new', scope: 'engine', text: 'support `index` for `anfra show`' },
        { kind: 'breaking', text: 'core.lineage changed' },
        { kind: 'improved', text: 'faster' },
      ]),
    });
    expect(host.querySelector('h3')!.textContent).toBe('v0.24.0');
    expect(host.querySelector('time')!.textContent).toBe('Dec 2, 2026');
    expect(host.querySelector('a')!.getAttribute('href')).toBe('https://github.com/holistics/anfra/releases/tag/v0.24.0');
    const kinds = [...host.querySelectorAll('section')].map((s) => s.getAttribute('data-kind'));
    expect(kinds).toEqual(['breaking', 'new', 'improved']);
    const badges = [...host.querySelectorAll('[data-slot="badge"]')].map((b) => [b.textContent, b.getAttribute('data-variant')]);
    expect(badges).toEqual([['Breaking', 'warning'], ['New', 'default'], ['Improved', 'highlight']]);
    const feature = host.querySelector('section[data-kind="new"] li')!;
    expect([...feature.querySelectorAll('code')].map((c) => c.textContent)).toEqual(['engine', 'index', 'anfra show']);
  });
});

describe('ReleaseNotesDialog', () => {
  const HISTORY = [
    release('0.24.0', '2026-12-02', [{ kind: 'new', text: 'a feature' }]),
    release('0.23.1', '2026-12-02'),
    release('0.23.0', '2026-11-20'),
    release('0.22.0', '2026-11-12'),
    release('0.21.0', '2026-11-04'),
    release('0.20.0', '2026-10-30'),
  ];
  const dialog = () => document.querySelector<HTMLElement>('[data-testid="release-notes"]');
  const rows = () => [...document.querySelectorAll<HTMLElement>('[data-release-row]')].map((r) => r.getAttribute('data-release-row'));

  it('shows one release alone, focus on Close, and offers the whole history', async () => {
    const onShowAll = vi.fn();
    await mount(ReleaseNotesDialog, {
      open: true, selected: '0.24.0', releases: HISTORY.slice(0, 1), scope: 'new', status: 'ready', onShowAll,
    });
    await settle();
    // The box that plays its resize is the dialog itself, so its shadow and corners go with it.
    expect(dialog()!.getAttribute('role')).toBe('dialog');
    expect(dialog()!.querySelector(':scope > div > header')).not.toBeNull();
    expect(dialog()!.hasAttribute('data-single')).toBe(true);
    expect(document.querySelector('[data-testid="release-rail"]')).toBeNull();
    expect(document.activeElement?.getAttribute('data-testid')).toBe('release-notes-close');
    document.querySelector<HTMLButtonElement>('[data-testid="all-release-notes"]')!.click();
    expect(onShowAll).toHaveBeenCalledOnce();
  });

  it('moves the focus to the rail when All release notes opens it', async () => {
    const scope = ref<'new' | 'all'>('new');
    await mountBare(TooltipProvider, {}, () => h(ReleaseNotesDialog, {
      open: true,
      selected: '0.24.0',
      releases: scope.value === 'all' ? HISTORY : HISTORY.slice(0, 1),
      scope: scope.value,
      status: 'ready',
      onShowAll: () => { scope.value = 'all'; },
    }));
    await settle();
    document.querySelector<HTMLButtonElement>('[data-testid="all-release-notes"]')!.click();
    await settle();
    expect(document.activeElement?.getAttribute('data-release-row')).toBe('0.24.0');
  });

  it('gives the focus back to its opener, or says it has none', async () => {
    const opener = document.createElement('button');
    document.body.append(opener);
    const open = ref(false);
    const onFocusLost = vi.fn();
    await mountBare(TooltipProvider, {}, () => h(ReleaseNotesDialog, {
      open: open.value,
      'onUpdate:open': (v: boolean) => { open.value = v; },
      selected: '0.24.0',
      releases: HISTORY.slice(0, 1),
      scope: 'new',
      status: 'ready',
      onFocusLost,
    }));
    opener.focus();
    open.value = true;
    await settle();
    open.value = false;
    await new Promise((resolve) => { setTimeout(resolve, 50); });
    await settle();
    expect(document.activeElement).toBe(opener);
    expect(onFocusLost).not.toHaveBeenCalled();

    opener.focus();
    open.value = true;
    await settle();
    opener.remove();
    await settle();
    await settle();
    open.value = false;
    await new Promise((resolve) => { setTimeout(resolve, 50); });
    await settle();
    expect(onFocusLost).toHaveBeenCalledOnce();
  });

  it('lists several releases in a rail by day, the unread marked, focus on the open one', async () => {
    await mount(ReleaseNotesDialog, {
      open: true,
      selected: '0.24.0',
      releases: HISTORY.slice(0, 2),
      scope: 'new',
      status: 'ready',
      isUnread: (v: string) => v === '0.23.1',
      changelogUrl: 'https://github.com/holistics/anfra/releases',
    });
    await settle();
    expect(rows()).toEqual(['0.24.0', '0.23.1']);
    expect(document.activeElement?.getAttribute('data-release-row')).toBe('0.24.0');
    expect(document.querySelector('[data-release-row="0.23.1"] [data-testid="unread-dot"]')).not.toBeNull();
    expect(document.querySelector('[data-release-row="0.23.1"]')!.textContent).toContain(', unread');
    expect(document.querySelector<HTMLAnchorElement>('[data-testid="changelog-link"]')!.href).toBe('https://github.com/holistics/anfra/releases');
  });

  it('switches releases with the arrow keys', async () => {
    const selected = ref('0.24.0');
    await mountBare(TooltipProvider, {}, () => h(ReleaseNotesDialog, {
      open: true,
      selected: selected.value,
      'onUpdate:selected': (v: string) => { selected.value = v; },
      releases: HISTORY.slice(0, 3),
      scope: 'new',
      status: 'ready',
    }));
    await settle();
    document.activeElement!.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowDown', bubbles: true }));
    await settle();
    expect(selected.value).toBe('0.23.1');
    expect(document.activeElement?.getAttribute('data-release-row')).toBe('0.23.1');
    expect(document.querySelector('[data-testid="release-view"]')!.getAttribute('data-version')).toBe('0.23.1');
  });

  it('shows four days of the history, then four more with Show older', async () => {
    await mount(ReleaseNotesDialog, {
      open: true, selected: '0.24.0', releases: HISTORY, scope: 'all', status: 'ready',
    });
    await settle();
    expect(rows()).toEqual(['0.24.0', '0.23.1', '0.23.0', '0.22.0', '0.21.0']);
    document.querySelector<HTMLButtonElement>('[data-testid="show-older"]')!.click();
    await settle();
    expect(rows()).toHaveLength(6);
    expect(document.querySelector('[data-testid="show-older"]')).toBeNull();
  });

  it('pulses while loading, and offers to try again when the notes could not load', async () => {
    const status = ref<'loading' | 'error'>('loading');
    const onRetry = vi.fn();
    await mountBare(TooltipProvider, {}, () => h(ReleaseNotesDialog, {
      open: true, selected: '', releases: [], scope: 'new', status: status.value, onRetry,
    }));
    await settle();
    expect(document.querySelector('[data-testid="release-loading"]')).not.toBeNull();
    expect(document.querySelector('[data-testid="release-rail"] [role="status"]')!.textContent).toContain('Loading the release notes');
    status.value = 'error';
    await settle();
    const error = document.querySelector('[data-testid="release-error"]')!;
    expect(error.textContent).toContain("Couldn't load the release notes");
    expect(error.textContent).toContain('Check your connection and try again');
    expect(error.getAttribute('role')).toBe('alert');
    error.querySelector<HTMLButtonElement>('[data-testid="release-retry"]')!.click();
    expect(onRetry).toHaveBeenCalledOnce();
  });
});

describe('UpdateButton', () => {
  // The newest: the label that leaves stays a frame while the next one arrives.
  const label = () => [...document.querySelectorAll('[data-testid="update-label"]')].at(-1)!.textContent;

  it('names the version, runs the update when pressed, and offers the other ways under its chevron', async () => {
    const onUpdate = vi.fn();
    const onCopy = vi.fn();
    const { host } = await mount(UpdateButton, { state: { phase: 'idle', progress: 0 }, version: '0.24.0', onUpdate, onCopy });
    expect(label()).toBe('Update to v0.24.0');
    host.querySelector<HTMLButtonElement>('[data-testid="update-main"]')!.click();
    expect(onUpdate).toHaveBeenCalledOnce();
    const more = host.querySelector<HTMLButtonElement>('[data-testid="update-more"]')!;
    expect(more.getAttribute('aria-label')).toBe('More ways to update');
    more.click();
    await settle();
    const items = [...document.querySelectorAll('[data-testid="update-options"] [role="menuitem"]')];
    expect(items.map((i) => i.textContent!.trim())).toEqual(['Copy update prompt', 'Copy terminal command']);
    (items[1] as HTMLElement).click();
    await settle();
    expect(onCopy).toHaveBeenCalledWith('command');
  });

  it('becomes the progress, can\'t be pressed again, and folds its chevron away while it runs', async () => {
    const state = ref<UpdateState>({ phase: 'downloading', progress: 0.46 });
    const onUpdate = vi.fn();
    const { host } = await mountBare(TooltipProvider, {}, () => h(UpdateButton, { state: state.value, version: '0.24.0', onUpdate }));
    await settle();
    const group = host.querySelector('[data-testid="update-button"]')!;
    expect(label()).toBe('Downloading 46%');
    expect(group.hasAttribute('data-busy')).toBe(true);
    expect(host.querySelector('[data-testid="update-more"]')!.hasAttribute('inert')).toBe(true);
    host.querySelector<HTMLButtonElement>('[data-testid="update-main"]')!.click();
    expect(onUpdate).not.toHaveBeenCalled();
    // Each phase is announced, never each percent: in the live region, and in the button's name.
    expect(host.querySelector('[role="status"]')!.textContent).toBe('Downloading the update');
    expect(host.querySelector('[data-testid="update-main"]')!.getAttribute('aria-label')).toBe('Downloading the update');
    state.value = { phase: 'checking', progress: 1 };
    await settle();
    expect(label()).toBe('Checking');
    // A turning glyph after the label, in a box of one width, so the label never shifts.
    const glyph = () => [...document.querySelectorAll('[data-testid="update-glyph"]')].at(-1)!;
    expect(glyph().className).toContain('w-4');
    const first = glyph().textContent;
    expect(first).toMatch(/^[⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏]$/);
    await new Promise((resolve) => { setTimeout(resolve, 200); });
    expect(glyph().textContent).not.toBe(first);
    expect(host.querySelector('[role="status"]')!.textContent).toBe('Checking the update');
    expect(group.hasAttribute('data-busy')).toBe(true);
    state.value = { phase: 'restarting', progress: 1 };
    await settle();
    expect(label()).toBe('Restarting…');
    expect(host.querySelector('[role="status"]')!.textContent).toBe('Restarting anfra');
    state.value = { phase: 'failed', progress: 0 };
    await settle();
    expect(label()).toBe('Try again');
    expect(group.hasAttribute('data-busy')).toBe(false);
  });

  it('sits in the card above the changelog, and hides the card\'s × while it runs', async () => {
    const state = ref<UpdateState>({ phase: 'idle', progress: 0 });
    const { host } = await mountBare(TooltipProvider, {}, () => h(ReleaseCard, {
      card: {
        kind: 'update', from: '0.21.0', to: '0.24.0', changelogUrl: 'https://github.com/holistics/anfra/releases',
      },
      update: state.value,
    }));
    const order = [...host.querySelectorAll('[data-testid="update-button"], [data-testid="release-card-changelog"]')].map((e) => e.getAttribute('data-testid'));
    expect(order).toEqual(['update-button', 'release-card-changelog']);
    expect(host.querySelector('[data-testid="release-card-dismiss"]')).not.toBeNull();
    state.value = { phase: 'starting', progress: 0 };
    await settle();
    await new Promise((resolve) => { setTimeout(resolve, 200); });
    expect(host.querySelector('[data-testid="release-card-dismiss"]')).toBeNull();
  });

  it('draws its menu in place in the sidebar\'s peek, so picking an item doesn\'t close the peek', async () => {
    const { host } = await mount(UpdateButton, { state: { phase: 'idle', progress: 0 }, version: '0.24.0', inPeek: true });
    host.querySelector<HTMLButtonElement>('[data-testid="update-more"]')!.click();
    await settle();
    expect(host.querySelector('[data-testid="update-options"]')).not.toBeNull();
    expect(document.body.style.pointerEvents).not.toBe('none');
  });
});
