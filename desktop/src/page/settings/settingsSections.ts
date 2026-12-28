// The settings' sections, in the order the sidebar lists them. A new one is an entry here, and its component.
import { Database, SlidersHorizontal } from '@lucide/vue';
import { markRaw, type Component } from 'vue';
import DataSourcesSection from './DataSourcesSection.vue';
import PreferencesSection from './PreferencesSection.vue';

export interface SettingsSection {
  id: string;
  label: string;
  /** One line under the section's title: what it sets, and for whom. */
  summary: string;
  icon: Component;
  component: Component;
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
    ],
  },
];

const sections = SETTINGS_GROUPS.flatMap((group) => group.sections);

export const DEFAULT_SECTION = sections[0].id;

export const sectionWith = (id: string): SettingsSection => sections.find((section) => section.id === id) ?? sections[0];
