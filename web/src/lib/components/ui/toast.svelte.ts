export type ToastTone = 'info' | 'success' | 'danger';
export type Toast = { id: number; message: string; tone: ToastTone };

// The toasts on screen, shared by every page. Toaster renders them.
export const toasts = $state<Toast[]>([]);

let nextId = 1;

/** Shows a short message; it goes away after `ms` milliseconds. An empty one shows nothing. */
export function toast(message: string, tone: ToastTone = 'info', ms = 5000): void {
	if (!message) return;
	const id = nextId++;
	toasts.push({ id, message, tone });
	setTimeout(() => dismiss(id), ms);
}

export function dismiss(id: number): void {
	const i = toasts.findIndex((t) => t.id === id);
	if (i >= 0) toasts.splice(i, 1);
}
