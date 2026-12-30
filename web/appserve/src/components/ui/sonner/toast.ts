import { markRaw } from 'vue';
import { toast } from 'vue-sonner';
import Toast from './Toast.vue';

export interface ToastMessage {
  /** Its icon and its role: an error is an alert, the rest a status. */
  type?: 'success' | 'error';
  title: string;
  description?: string;
  action?: { label: string, onClick: () => void };
}

export interface ToastOptions {
  /** How long it stays, in ms: Infinity until it's dismissed. */
  duration?: number;
  /** The Toaster to show it in, by its id: the page's when none. */
  toasterId?: string;
  onDismiss?: (id: string | number) => void;
}

/**
 * Shows a toast in the kit's look: sonner places it, stacks it and times it, pausing while it's
 * hovered; what's in it is the kit's Toast.
 */
export function showToast (message: ToastMessage, { duration, toasterId, onDismiss }: ToastOptions = {}): string | number {
  return toast.custom(markRaw(Toast), {
    componentProps: message,
    duration,
    toasterId,
    onDismiss: onDismiss && ((dismissed) => onDismiss(dismissed.id)),
  });
}

export const dismissToast = (id: string | number): void => { toast.dismiss(id); };
