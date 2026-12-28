// The settings' sections, in the order the sidebar lists them. A new one is an entry here, and its component.
import {
  Cloud, Database, FileCog, SlidersHorizontal, SquareMousePointer,
} from '@lucide/vue';
import { markRaw, type Component } from 'vue';
import CloudSection from './CloudSection.vue';
import DataSourcesSection from './DataSourcesSection.vue';
import PreferencesSection from './PreferencesSection.vue';
import RepoSettingsSection from './RepoSettingsSection.vue';

export interface SettingsSection {
  id: string;
  label: string;
  /** One line under the section's title: what it sets, and for whom. */
  summary: string;
  icon: Component;
  component: Component;
  /** What the component is given, for one that shows several sections. */
  props?: Record<string, unknown>;
}

/** What applies to the whole app, and what applies to the open project alone. */
export const SETTINGS_GROUPS: { label: string, sections: SettingsSection[] }[] = [
  {
    label: 'App',
    sections: [
      {
        id: 'preferences', label: 'Preferences', summary: 'How anfra Desktop works on this computer, in every project.', icon: markRaw(SlidersHorizontal), component: markRaw(PreferencesSection),
      },
    ],
  },
  {
    label: 'Project',
    sections: [
      {
        id: 'data-sources', label: 'Data sources', summary: "The databases this project's models query.", icon: markRaw(Database), component: markRaw(DataSourcesSection),
      },
      {
        id: 'repo-settings', label: 'Repo settings', summary: "How this project's queries run.", icon: markRaw(FileCog), component: markRaw(RepoSettingsSection), props: { parts: ['query', 'aql'] },
      },
      {
        id: 'data-apps', label: 'Data Apps', summary: "What this project's Data Apps may reach, and the tools they have.", icon: markRaw(SquareMousePointer), component: markRaw(RepoSettingsSection), props: { parts: ['apps'] },
      },
      {
        id: 'cloud', label: 'anfra Cloud', summary: 'The organization this project publishes to, and your sign-in to it.', icon: markRaw(Cloud), component: markRaw(CloudSection),
      },
    ],
  },
];

const sections = SETTINGS_GROUPS.flatMap((group) => group.sections);

export const DEFAULT_SECTION = sections[0].id;

export const sectionWith = (id: string): SettingsSection => sections.find((section) => section.id === id) ?? sections[0];
