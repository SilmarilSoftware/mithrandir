// The colour theme: Light, Dark or Match system, remembered per browser.
// static/theme.js applies the stored choice before the first paint; this
// module changes it and follows the system while the choice is Match system.
// app.css holds the two palettes, keyed on <html data-theme>.

export type ThemeChoice = 'system' | 'light' | 'dark';

export const themeChoices: { value: ThemeChoice; label: string }[] = [
	{ value: 'system', label: 'System' },
	{ value: 'light', label: 'Light' },
	{ value: 'dark', label: 'Dark' }
];

const storageKey = 'mithrandir.theme';

/** The choice this browser stored, or 'system' when none is. */
export function storedTheme(): ThemeChoice {
	try {
		const value = localStorage.getItem(storageKey);
		return value === 'light' || value === 'dark' ? value : 'system';
	} catch {
		return 'system';
	}
}

export const theme = $state<{ choice: ThemeChoice }>({ choice: storedTheme() });

/** The theme a choice shows, given whether the system prefers light. */
export function resolveTheme(choice: ThemeChoice, systemLight: boolean): 'light' | 'dark' {
	if (choice === 'system') return systemLight ? 'light' : 'dark';
	return choice;
}

function lightQuery(): MediaQueryList | undefined {
	return typeof globalThis.matchMedia === 'function'
		? globalThis.matchMedia('(prefers-color-scheme: light)')
		: undefined;
}

/** Sets <html data-theme> from the current choice. */
export function applyTheme(): void {
	document.documentElement.dataset.theme = resolveTheme(
		theme.choice,
		lightQuery()?.matches ?? false
	);
}

/** Makes choice the theme and remembers it in this browser. */
export function chooseTheme(choice: ThemeChoice): void {
	theme.choice = choice;
	try {
		localStorage.setItem(storageKey, choice);
	} catch {
		// Storage can be blocked; the choice then lasts until a reload.
	}
	applyTheme();
}

/** Re-applies the theme when the system switches; returns the stop function. */
export function followSystemTheme(): () => void {
	const query = lightQuery();
	if (!query) return () => {};
	query.addEventListener('change', applyTheme);
	return () => query.removeEventListener('change', applyTheme);
}
