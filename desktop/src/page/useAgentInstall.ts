// Whether the app has its own copy of the agent, as it changes.
import { onBeforeUnmount, onMounted, ref } from 'vue';
import type { AgentInstallState } from '../bridge';

export function useAgentInstall () {
  const { request, on } = window.anfraDesktop;
  const install = ref<AgentInstallState>();
  onBeforeUnmount(on('agent.state', (next) => { install.value = next; }));
  onMounted(async () => {
    const now = await request('agent.state');
    install.value ??= now;
  });
  return install;
}
