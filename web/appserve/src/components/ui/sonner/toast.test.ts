import {
  afterEach, beforeAll, describe, expect, it, vi,
} from 'vitest';
import { h, type Component } from 'vue';
import { TooltipProvider } from '@/components/ui/tooltip';
import { mount, unmountAll } from '@/test/mount';
import Toast from './Toast.vue';

afterEach(unmountAll);

beforeAll(() => {
  // jsdom has no ResizeObserver, which a tooltip's arrow measures with.
  globalThis.ResizeObserver ??= class { observe () {} unobserve () {} disconnect () {} } as unknown as typeof ResizeObserver;
});

const show = (props: Record<string, unknown>) => mount(TooltipProvider, {}, () => h(Toast as Component, props));

describe('Toast', () => {
  it('sets an error as an alert: its icon, its title, the description, then its action, from the kit', async () => {
    const onClick = vi.fn();
    const { host } = await show({
      type: 'error', title: "Couldn't update to v0.24.0", description: 'Try again, or have your agent run the update', action: { label: 'Copy prompt', onClick },
    });
    const toast = host.querySelector('[data-slot="toast"]')!;
    expect(toast.getAttribute('role')).toBe('alert');
    expect(toast.querySelector('svg')!.getAttribute('class')).toContain('icon-danger-default');
    const parts = [...toast.querySelectorAll('[data-slot^="toast-"]')].map((e) => e.getAttribute('data-slot'));
    expect(parts).toEqual(['toast-title', 'toast-description', 'toast-action', 'toast-dismiss']);
    const action = toast.querySelector<HTMLButtonElement>('[data-slot="toast-action"]')!;
    expect(action.textContent!.trim()).toBe('Copy prompt');
    expect(action.className).toContain('h-7');
    action.click();
    expect(onClick).toHaveBeenCalledOnce();
  });

  it('sets a confirmation as a status, and closes from its own × inside it', async () => {
    const onCloseToast = vi.fn();
    const { host } = await show({ type: 'success', title: 'Prompt copied', description: 'Paste it into your agent to update anfra', onCloseToast });
    const toast = host.querySelector('[data-slot="toast"]')!;
    expect(toast.getAttribute('role')).toBe('status');
    expect(toast.querySelector('svg')!.getAttribute('class')).toContain('icon-success-default');
    expect(toast.querySelector('[data-slot="toast-action"]')).toBeNull();
    const dismiss = toast.querySelector<HTMLButtonElement>('[data-slot="toast-dismiss"]')!;
    expect(dismiss.getAttribute('aria-label')).toBe('Dismiss');
    expect(dismiss.querySelector('svg')!.getAttribute('class')).toContain('lucide-x');
    dismiss.click();
    expect(onCloseToast).toHaveBeenCalledOnce();
  });
});
