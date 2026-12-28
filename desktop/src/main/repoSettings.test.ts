import { expect, it } from 'vitest';
import { settingsFrom } from './repoSettings';

// What `anfra config show --with-schema --json` answers, cut to one setting of each type.
const shown = {
  settings: [
    { key: 'apps.allow_origins', value: ['https://a.example.com'], set_by: '.anfra/config.yml' },
    { key: 'query.default.input.timezone', value: 'Etc/UTC', set_by: 'default' },
    { key: 'query.default.cache.duration', value: null, set_by: 'default' },
    { key: 'query.locked_defaults', value: [], set_by: 'default' },
    { key: 'query.cache.enabled', value: false, set_by: '.anfra/config.local.yml' },
  ],
  schema: {
    properties: {
      apps: { title: 'Data apps', properties: { allow_origins: { title: 'Allowed origins', description: 'Servers', type: 'array', items: { type: 'string' }, 'x-anfra-group': 'apps' } } },
      query: {
        title: 'Queries',
        properties: {
          default: {
            title: 'Defaults',
            properties: {
              input: { properties: { timezone: { title: 'Time zone', type: 'string', 'x-anfra-format': 'timezone', 'x-anfra-group': 'query.default' } } },
              cache: { properties: { duration: { title: 'Cache duration', type: 'string', 'x-anfra-format': 'duration', 'x-anfra-group': 'query.default' } } },
            },
          },
          locked_defaults: { title: 'Locked defaults', type: 'array', items: { type: 'string', enum: ['input.timezone'] }, 'x-anfra-group': 'query.default' },
          cache: { title: 'Cache', properties: { enabled: { title: 'Query cache', type: 'boolean', 'x-anfra-group': 'query.cache' } } },
        },
      },
    },
  },
};

it('describes each setting with what anfra says about it', () => {
  expect(settingsFrom(shown)).toEqual([
    { key: 'apps.allow_origins', label: 'Allowed origins', description: 'Servers', headings: ['Data apps', 'Data apps'], value: ['https://a.example.com'], setBy: 'project', type: 'list' },
    { key: 'query.default.input.timezone', label: 'Time zone', description: '', headings: ['Queries', 'Defaults'], value: 'Etc/UTC', setBy: 'default', type: 'timezone' },
    { key: 'query.default.cache.duration', label: 'Cache duration', description: '', headings: ['Queries', 'Defaults'], setBy: 'default', type: 'text' },
    { key: 'query.locked_defaults', label: 'Locked defaults', description: '', headings: ['Queries', 'Defaults'], value: [], setBy: 'default', type: 'list', options: ['input.timezone'] },
    { key: 'query.cache.enabled', label: 'Query cache', description: '', headings: ['Queries', 'Cache'], value: false, setBy: 'computer', type: 'boolean' },
  ]);
});
