/**
 * Overview: the tab the panel opens on. Is this app healthy, and where to look: a status bar of
 * the queries' states, a trust card per app, stat cards, the problems (runtime errors among them),
 * the console lines the host captured, what the reader changed, and the environment the frame runs
 * in. Every count and problem links to where it is, or opens to its stack.
 */
import type { InspectedApp, ResolvedDatasetDescriptor } from '../../../common/types';
import type { TabContext } from '../../../host/contributions';
import type { Snapshot } from '../../../host/panel';
import { changesOf } from '../model/changes';
import {
  formatAgo, formatTime, plural, sameClock, usageOf,
} from '../model/format';
import { controlTargets } from '../model/inputs';
import { type Problem, problemsOf, queryCounts } from '../model/problems';
import { isCurrent, queryOf, type RequestEntry } from '../model/requests';
import {
  appTrust, LEVELS, TRUST_LEVELS, type Trust,
} from '../model/trust';
import { QUERIES_TAB, type LinkTarget, type QueriesFilter } from '../model/types';
import { follow, stateOf } from '../state';
import { PLUGIN_VERSION } from '../../version';
import {
  type Children, badge, collapsible, control, drawTab, fields, h, icon, link, note, popover, trustBars,
} from '../view';

/** How many problems the list shows before "Show all". */
const FIRST_PROBLEMS = 5;

/** How often "how long ago" moves on. */
const TICK_MS = 30_000;

const CSS = `
.overview { display: flex; flex-direction: column; gap: 10px; padding-top: 8px; }
.statusbar { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; }
.statusbar .pop-trigger { gap: 5px; cursor: pointer; }
.count { border: 0; font-variant-numeric: tabular-nums; cursor: pointer; }
.count:hover { filter: brightness(0.95); }
.count.executing::before { animation: pulse 1.2s ease-in-out infinite; }
.tile { padding: 12px 14px; border-radius: 10px; background: var(--subtle); min-width: 0; }
.eyebrow { margin: 0; display: flex; align-items: center; gap: 6px; font-size: 12px; font-weight: 500; color: var(--anfra-color-muted); }
.eyebrow strong { color: var(--anfra-color-fg); }
.eyebrow .pop-trigger { color: var(--anfra-color-muted); cursor: help; }
.trust-row { display: flex; align-items: center; gap: 12px; margin-top: 8px; }
.trust-level { margin: 0; font-size: 18px; font-weight: 600; line-height: 1.2; }
.trust-level span { display: block; font-size: 13px; font-weight: 500; }
.trust-why { margin: 2px 0 0; font-size: 12px; color: var(--anfra-color-muted); }
.stats { display: grid; gap: 10px; }
.stats.three { grid-template-columns: repeat(3, minmax(0, 1fr)); }
.stats.two { grid-template-columns: repeat(2, minmax(0, 1fr)); }
.stat { position: relative; display: flex; flex-direction: column; align-items: flex-start; gap: 2px; border: 0; text-align: left; }
.stat:hover:not(:disabled) { background: var(--hover); }
.stat .go { position: absolute; top: 12px; right: 12px; color: var(--anfra-color-muted); opacity: 0; }
.stat:hover .go, .stat:focus-visible .go { opacity: 1; }
.stat-value { font-size: 18px; font-weight: 600; font-variant-numeric: tabular-nums; }
.stat-detail { width: 100%; font-size: 12px; color: var(--anfra-color-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.problems { list-style: none; margin: 4px 0 0; padding: 0; }
.problem { display: flex; align-items: flex-start; gap: 8px; width: 100%; border: 0; border-radius: 6px; background: none; padding: 5px 6px; text-align: left; overflow-wrap: anywhere; }
.problem:hover { background: var(--hover); }
.problem .mark { flex: none; width: 8px; height: 8px; margin-top: 6px; border-radius: 50%; }
.problem .mark.error { background: var(--anfra-color-danger); } .problem .mark.warn { background: var(--warn); }
.problem .times { flex: none; margin-left: auto; font-size: 12px; color: var(--anfra-color-muted); font-variant-numeric: tabular-nums; }
.problem-detail, .console > li { margin: 0; font-family: var(--anfra-font-mono); font-size: 11px; white-space: pre-wrap; overflow-wrap: anywhere; }
.problem-detail { margin: 0 6px 6px 22px; padding: 6px 8px; border-radius: 6px; background: var(--subtle); color: var(--anfra-color-muted); }
.console { list-style: none; margin: 0; padding: 0; max-height: 240px; overflow: auto; }
.console > li { display: flex; gap: 8px; padding: 2px 0; }
.console > li.error { color: var(--anfra-color-danger); } .console > li.warn { color: var(--warn); }
.console .at { flex: none; color: var(--anfra-color-muted); }
.overview > h5 { margin: 6px 0 0; }
.tile.collapsible { padding: 6px 12px; }
.tile.collapsible > summary { font-weight: 500; }
.tile.collapsible > summary .muted { flex: none; margin-left: auto; font-weight: normal; font-size: 12px; white-space: nowrap; }
.changes { list-style: none; margin: 0; padding: 0; }
.change { display: flex; align-items: center; gap: 2px; padding: 3px 0; }
.change > .link { flex: 1; min-width: 0; flex-direction: column; align-items: flex-start; color: var(--anfra-color-fg); font-size: 12px; text-align: left; }
.change .from { text-decoration: line-through; color: var(--anfra-color-muted); }
.warning { margin: 0 0 8px; padding: 6px 8px; border-radius: 6px; background: var(--warn-bg); color: var(--warn); font-size: 12px; }
.levels { list-style: none; margin: 6px 0 0; padding: 0; display: flex; flex-direction: column; gap: 2px; }
.levels > li { display: flex; align-items: flex-start; gap: 8px; padding: 3px 6px; border-radius: 6px; }
.levels > li > .bars { margin-top: 3px; }
.levels > li[aria-current] { background: var(--hover); }
.levels ul { margin: 1px 0 0; padding-left: 14px; color: var(--anfra-color-muted); }
.trust-pop { display: block; width: 300px; }
.trust-pop header { display: flex; align-items: center; gap: 8px; font-weight: 600; }
`;

export default function overviewTab (root: ShadowRoot, context: TabContext): () => void {
  const doc = context.document;
  const { panel, mount } = context;
  const state = stateOf(mount);
  let allProblems = false;
  /** The runtime problems opened to their detail, by message. */
  const opened = new Set<string>();
  const reveal = (target: LinkTarget) => follow(panel, state, target);
  const showQueries = (filter: QueriesFilter) => reveal({ tab: QUERIES_TAB, filter });

  /** Where this app stands and why, then every level with what it means. */
  const trustLevels = (trust: Trust) => h(doc, 'span', { class: 'trust-pop', 'data-testid': 'trust-levels' },
    h(doc, 'header', {}, trustBars(doc, trust, 'md'), h(doc, 'span', { class: `tone-${trust.tone}` }, `Level ${trust.level} · ${TRUST_LEVELS[trust.level].name}`)),
    h(doc, 'span', { class: 'trust-why' }, trust.text),
    h(doc, 'p', { class: 'trust-why' }, 'How far the numbers trace back to the semantic layer:'),
    h(doc, 'ol', { class: 'levels' }, LEVELS.map((level) => {
      const { name, points, tone } = TRUST_LEVELS[level];
      return h(doc, 'li', { 'aria-current': level === trust.level ? 'true' : undefined },
        trustBars(doc, { level, tone, text: '' }, 'sm'),
        h(doc, 'span', {}, h(doc, 'strong', {}, `${level}. ${name}`), h(doc, 'ul', {}, points.map((point) => h(doc, 'li', {}, point)))));
    })));

  function statusBar (apps: InspectedApp[]): HTMLElement {
    const counts = queryCounts(apps);
    const items = [
      { n: counts.success, label: 'ok', dot: 'success', tone: 'success', filter: 'all' },
      { n: counts.error, label: 'error', dot: 'error', tone: 'danger', filter: 'errors' },
      { n: counts.executing, label: 'running', dot: 'executing', tone: 'highlight', filter: 'all' },
      { n: counts.idle, label: 'idle', dot: 'idle', tone: undefined, filter: 'all' },
      { n: counts.dirty + counts.dirtyControls, label: 'dirty', dot: 'dirty', tone: 'warning', filter: 'dirty' },
    ] as const;
    const shown = items.filter((item) => item.n > 0);
    const trust = apps.length ? apps.map(appTrust).reduce((lowest, t) => (t.level < lowest.level ? t : lowest)) : undefined;
    return h(doc, 'div', { class: 'statusbar', 'data-testid': 'status-bar' },
      trust && popover(doc, [h(doc, 'span', { class: `tone-${trust.tone}` }, `L${trust.level}`), TRUST_LEVELS[trust.level].name], () => trustLevels(trust), {
        ...badge('neutral', 'pop-trigger'), 'data-key': 'status:trust', 'data-testid': 'status-trust', 'aria-label': `Trust level ${trust.level}: ${TRUST_LEVELS[trust.level].name}`,
      }),
      shown.length === 0 && h(doc, 'span', { class: 'a-pill', 'data-testid': 'status-none' }, 'No queries'),
      shown.map((item) => h(doc, 'button', {
        type: 'button',
        // A status pill: its dot is the pill's own.
        class: `a-pill count ${item.dot}`,
        'data-tone': item.tone,
        'data-tip': 'Show in Queries',
        'data-key': `status:${item.label}`,
        'data-testid': `status-${item.label}`,
        onclick: () => showQueries(item.filter),
      }, `${item.n} ${item.label}`)));
  }

  function trustCard (app: InspectedApp, label: string | undefined): HTMLElement {
    const trust = appTrust(app);
    return h(doc, 'section', { class: 'tile', 'data-testid': 'trust-card' },
      h(doc, 'p', { class: 'eyebrow' },
        h(doc, 'span', {}, label && h(doc, 'strong', {}, `${label} · `), 'Trust level'),
        popover(doc, icon(doc, 'info'), () => trustLevels(trust), { 'aria-label': 'About trust levels', 'data-key': `trust:${label ?? ''}` })),
      h(doc, 'div', { class: 'trust-row' },
        trustBars(doc, trust, 'lg'),
        h(doc, 'div', {},
          h(doc, 'p', { class: `trust-level tone-${trust.tone}` }, `Level ${trust.level}`, h(doc, 'span', {}, TRUST_LEVELS[trust.level].name)),
          h(doc, 'p', { class: 'trust-why' }, trust.text))));
  }

  function stat (id: string, title: string, value: Children, detail: string, onclick?: () => void, tone?: 'warn' | 'error'): HTMLElement {
    return h(doc, 'button', {
      type: 'button',
      class: 'tile stat',
      disabled: !onclick,
      'data-key': `stat:${id}`,
      'data-testid': `stat-${id}`,
      onclick,
    },
    h(doc, 'span', { class: 'eyebrow' }, title),
    h(doc, 'span', { class: `stat-value${tone ? ` tone-${tone}` : ''}` }, value),
    h(doc, 'span', { class: 'stat-detail', 'data-tip': detail }, detail),
    onclick && h(doc, 'span', { class: 'go' }, icon(doc, 'chevron')));
  }

  function stats (apps: InspectedApp[], problems: Problem[], requests: readonly RequestEntry[]): HTMLElement[] {
    const counts = queryCounts(apps);
    const errors = problems.filter((problem) => problem.level === 'error').length;
    const warnings = problems.length - errors;
    const controls = apps.reduce((n, app) => n + Object.keys(app.controls).length, 0);
    const unapplied = counts.dirtyControls;
    const last = requests.findLast((entry) => entry.call === 'core.submitQuery' && entry.status !== 'pending');
    const stamped = last && queryOf(last);
    // Linked only while the app still has it.
    const lastQuery = stamped && isCurrent(stamped, apps) ? stamped : undefined;
    const first = problems[0];
    const queries = [
      `${counts.success} ok`,
      counts.error && `${counts.error} failed`,
      counts.executing && `${counts.executing} running`,
      counts.idle && `${counts.idle} idle`,
    ].filter(Boolean).join(' · ');
    return [
      h(doc, 'div', { class: 'stats three' },
        stat('problems', 'Problems', String(problems.length), problems.length ? `${plural(errors, 'error')} · ${plural(warnings, 'warning')}` : 'None found',
          // Failed queries are what Queries' Errors filter lists; warnings have no such list.
          counts.error ? () => showQueries('errors') : first?.target ? () => reveal(first.target!) : undefined,
          errors ? 'error' : warnings ? 'warn' : undefined),
        stat('queries', 'Queries', String(counts.total), queries, () => showQueries('all'), counts.error ? 'error' : undefined),
        stat('controls', 'Controls', String(controls), unapplied ? `${unapplied} unapplied` : 'All applied', () => showQueries('all'), unapplied ? 'warn' : undefined)),
      h(doc, 'div', { class: 'stats two' },
        stat('last-request', 'Last request', last ? h(doc, 'span', { 'data-tip': formatTime(last.at) }, formatAgo(last.at)) : '—',
          last ? (lastQuery?.name ?? (stamped ? `${stamped.name} (removed)` : 'no query')) : 'Nothing has run yet',
          lastQuery && (() => reveal({ entity: 'query', ...lastQuery })),
          last?.status === 'error' ? 'error' : undefined),
        stat('last-duration', 'Last run duration', last?.durationMs !== undefined ? `${last.durationMs} ms` : '—',
          !last ? '—' : last.status !== 'ok' ? last.status : last.fromCache ? 'from cache' : 'from database')),
    ];
  }

  function problemsList (problems: Problem[]): Children {
    if (problems.length === 0) return undefined;
    const shown = allProblems ? problems : problems.slice(0, FIRST_PROBLEMS);
    return [
      h(doc, 'h5', {}, 'Problems'),
      h(doc, 'ul', { class: 'problems', 'data-testid': 'problems' }, shown.map((problem, i) => {
        const { target, detail } = problem;
        const open = !target && !!detail && opened.has(problem.message);
        return h(doc, 'li', {},
          h(doc, 'button', {
            type: 'button',
            class: 'problem',
            'data-key': `problem:${i}`,
            'data-testid': 'problem',
            'aria-expanded': !target && detail ? String(open) : undefined,
            onclick: () => {
              if (target) { reveal(target); return; }
              if (!detail) return;
              if (open) opened.delete(problem.message); else opened.add(problem.message);
              tab.redraw();
            },
          },
          h(doc, 'span', { class: `mark ${problem.level}`, role: 'img', 'aria-label': problem.level === 'error' ? 'Error' : 'Warning' }),
          problem.message,
          !!problem.count && h(doc, 'span', { class: 'times', 'aria-label': `${problem.count} times` }, `×${problem.count}`)),
          open && h(doc, 'pre', { class: 'problem-detail', 'data-testid': 'problem-detail' }, detail));
      })),
      problems.length > FIRST_PROBLEMS && link(doc, allProblems ? 'Show fewer' : `Show all ${problems.length}`, () => {
        allProblems = !allProblems;
        tab.redraw();
      }, { 'data-key': 'problems:all', 'data-testid': 'problems-all' }),
    ];
  }

  /** The frame's console lines, when the host captures them: collapsed, since they are not problems. */
  function consoleLines (): Children {
    const lines = state.console;
    if (lines.length === 0) return undefined;
    return collapsible(doc, 'console', ['Console', h(doc, 'span', { class: 'muted' }, plural(lines.length, 'line'))], () => h(doc, 'ul', { class: 'console', 'data-testid': 'console' },
      lines.map((line) => h(doc, 'li', { class: line.level }, h(doc, 'span', { class: 'at' }, formatTime(line.at)), line.message))), { class: 'tile' });
  }

  /** What the reader changed from the app as declared: controls off their declared default. */
  function changes (snapshot: Snapshot): HTMLElement {
    const { apps, structure } = snapshot;
    const list = changesOf(apps);
    return collapsible(doc, 'changes', ['Changes from the original', h(doc, 'span', { class: 'muted' }, list.length ? plural(list.length, 'change') : 'none')], () => (list.length === 0
      ? h(doc, 'p', { class: 'muted' }, 'Every control is still as the app declared it.')
      : h(doc, 'ul', { class: 'changes', 'data-testid': 'changes' }, list.map((change) => {
        const index = apps.findIndex((candidate) => candidate.name === change.app);
        const app = apps[index] as InspectedApp;
        const targets = controlTargets(app, change.name).map((target) => target.query);
        const show = () => reveal({ entity: 'control', app: change.app, name: change.name });
        return h(doc, 'li', { class: 'change', 'data-testid': 'change' },
          link(doc, [
            h(doc, 'strong', {}, `${apps.length > 1 ? `App ${index + 1} · ` : ''}${change.name}`),
            h(doc, 'span', {}, h(doc, 'span', { class: 'from' }, change.from), ' → ', change.to),
          ], show, { 'data-tip': targets.length ? `Applies to ${targets.join(', ')}` : 'Applies to no query', 'data-key': `change:${change.app}/${change.name}` }),
          usageOf(structure, 'control', change.app, change.name) && h(doc, 'button', {
            type: 'button',
            ...control('row-action'),
            'data-tip': 'Highlight on the page',
            'aria-label': 'Highlight on the page',
            'data-testid': 'change-locate',
            onclick: () => panel.locate({ app: change.app, kind: 'control', name: change.name }),
          }, icon(doc, 'locate')),
          h(doc, 'button', {
            type: 'button', ...control('row-action'), 'data-tip': 'Show in Queries', 'aria-label': 'Show in Queries', 'data-testid': 'change-show', onclick: show,
          }, icon(doc, 'query')));
      }))), { class: 'tile' });
  }

  function environment (apps: InspectedApp[]): HTMLElement {
    const { user } = mount;
    const descriptors = Object.values(mount.datasets);
    const isPartial = (dataset: ResolvedDatasetDescriptor) => dataset.permissions.read === 'partial';
    const isUnseen = (dataset: ResolvedDatasetDescriptor) => dataset.permissions.read === 'none';
    const mark = (dataset: ResolvedDatasetDescriptor) => (isPartial(dataset) ? ' (partial)' : isUnseen(dataset) ? ' (no access)' : '');
    const datasets = descriptors.map((dataset) => `${dataset.label || dataset.name}${mark(dataset)}`);
    const partial = descriptors.some(isPartial);
    const unseen = descriptors.some(isUnseen);
    // An app without a timezone of its own runs in the tenant's, which the host doesn't know.
    const label = (index: number) => (apps.length > 1 ? `App ${index + 1}` : 'the app');
    const queriesTimezone = (app: InspectedApp) => app.queryInput?.timezone ?? app.timezone;
    const mismatched = apps.flatMap((app, index) => {
      const timezone = queriesTimezone(app);
      return timezone && !sameClock(timezone, user.timezone) ? [`${label(index)}'s queries run in ${timezone}`] : [];
    });
    // An app whose query.default.input differs from its own: its UI and its results can disagree.
    const overridden = apps.flatMap((app, index) => ([
      ['timezone', app.timezone, app.queryInput?.timezone],
      ['weekStartDay', app.weekStartDay, app.queryInput?.weekStartDay],
    ] as const).flatMap(([setting, own, queries]) => (own && queries && !(setting === 'timezone' ? sameClock(own, queries) : own === queries)
      ? [`${apps.length > 1 ? `App ${index + 1}'s` : 'The app\'s'} queries use ${queries} (query.default.input.${setting}), not the app's ${own}, so dates in its UI and in its results may differ.`]
      : [])));
    const perApp = (index: number, what: string) => (apps.length > 1 ? `App ${index + 1} ${what}` : `App ${what}`);
    return collapsible(doc, 'environment', 'Environment', () => [
      mismatched.length > 0 && h(doc, 'p', { class: 'warning', role: 'note', 'data-testid': 'timezone-warning' },
        `The reader is in ${user.timezone}, but ${mismatched.join(', ')}: dates are computed in the queries' timezone.`),
      ...overridden.map((text) => h(doc, 'p', { class: 'warning', role: 'note', 'data-testid': 'query-default-warning' }, text)),
      partial && h(doc, 'p', { class: 'warning', role: 'note', 'data-testid': 'partial-datasets-warning' },
        'A partial dataset holds only the fields the app\'s filters and control mappings name. '
        + 'Code that reads other fields of it from Anfra.datasets finds them missing.'),
      unseen && h(doc, 'p', { class: 'warning', role: 'note', 'data-testid': 'unseen-datasets-warning' },
        'You can\'t see the fields of a dataset marked "no access", so Anfra.datasets has none for it.'),
      fields(doc, [
        ['SDK', PLUGIN_VERSION],
        ['Reader', `${user.name} · ${user.email} · ${user.role}`],
        ['Reader timezone', user.timezone],
        ...apps.map((app, index) => [perApp(index, 'timezone'), app.timezone || 'tenant default'] as const),
        ...apps.map((app, index) => [perApp(index, 'week start day'), app.weekStartDay || 'server default'] as const),
        ['Generated SQL', user.permissions.canViewGeneratedSql ? 'can view' : 'hidden'],
        ['Export', user.permissions.canExportData ? 'allowed' : 'not allowed'],
        // The log keeps the newest 200, so this stops there.
        ['Requests', `${state.requests.entries().length} since the app loaded`],
        [`Datasets (${datasets.length})`, datasets.join(', ') || 'none'],
      ], { 'data-testid': 'environment' }),
    ], { class: 'tile' });
  }

  const tab = drawTab(root, context, () => {
    const { snapshot } = panel;
    if (!snapshot) return note(doc, 'Waiting for the Data App…', { 'data-testid': 'inspect-waiting' });
    const { apps } = snapshot;
    const problems = problemsOf(snapshot, undefined, state.errors);
    return h(doc, 'div', { class: 'overview' },
      statusBar(apps),
      apps.length === 0
        ? note(doc, "This Data App hasn't created an SDK app.", { 'data-testid': 'no-apps' })
        : apps.map((app, index) => trustCard(app, apps.length > 1 ? `App ${index + 1}` : undefined)),
      stats(apps, problems, state.requests.entries()),
      problemsList(problems),
      consoleLines(),
      changes(snapshot),
      environment(apps));
  }, { also: [state.subscribe] });
  root.append(h(doc, 'style', {}, CSS));
  const timer = setInterval(tab.redraw, TICK_MS);
  return () => {
    clearInterval(timer);
    tab.dispose();
  };
}
