// The project's settings, as `anfra config` has them. What each one is, and the values it takes, are anfra's own, so
// a setting that a newer anfra adds shows without a change here.
import type { RepoSetting, SettingValue } from '../bridge';

/** What `anfra config show --with-schema` answers. */
export interface ShownConfig {
  settings: { key: string, value: SettingValue | null, set_by: string }[];
  /** The JSON Schema of .anfra/config.yml. */
  schema: SchemaNode;
}

interface SchemaNode {
  title?: string;
  description?: string;
  type?: string;
  enum?: string[];
  items?: SchemaNode;
  properties?: Record<string, SchemaNode>;
  'x-anfra-format'?: string;
  /** The key of the section it is shown under. */
  'x-anfra-group'?: string;
}

const SET_BY: Record<string, RepoSetting['setBy']> = { '.anfra/config.yml': 'project', '.anfra/config.local.yml': 'computer' };

export function settingsFrom ({ settings, schema }: ShownConfig): RepoSetting[] {
  const nodeAt = (key: string) => key.split('.').reduce<SchemaNode | undefined>((node, name) => node?.properties?.[name], schema);
  const headingOf = (key: string) => nodeAt(key)?.title ?? key;
  return settings.map(({ key, value, set_by: setBy }) => {
    const node = nodeAt(key) ?? {};
    const group = node['x-anfra-group'] ?? key.split('.')[0];
    const options = node.enum ?? node.items?.enum;
    return {
      key,
      label: node.title ?? key,
      description: node.description ?? '',
      headings: [headingOf(group.split('.')[0]), headingOf(group)],
      ...value !== null && { value },
      setBy: SET_BY[setBy] ?? 'default',
      type: typeOf(node),
      ...options && { options },
    };
  });
}

function typeOf (node: SchemaNode): RepoSetting['type'] {
  if (node.type === 'boolean') return 'boolean';
  if (node.type === 'array') return 'list';
  return node['x-anfra-format'] === 'timezone' ? 'timezone' : 'text';
}
