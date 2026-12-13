// Colour theme: light, dark or following the system. The choice is kept in
// localStorage; app.html applies it before the first paint.

export type Theme = 'light' | 'dark' | 'system';
export const themes: Theme[] = ['system', 'light', 'dark'];
const STORAGE_KEY = 'hs-panel.theme';

function saved(): Theme {
	const v = typeof localStorage !== 'undefined' ? localStorage.getItem(STORAGE_KEY) : null;
	return v === 'light' || v === 'dark' ? v : 'system';
}

export const theme = $state({ value: saved() });

const media = () =>
	typeof matchMedia !== 'undefined' ? matchMedia('(prefers-color-scheme: dark)') : null;

function apply() {
	if (typeof document === 'undefined') return;
	const dark = theme.value === 'dark' || (theme.value === 'system' && !!media()?.matches);
	document.documentElement.classList.toggle('dark', dark);
}

export function setTheme(t: Theme) {
	theme.value = t;
	if (t === 'system') localStorage.removeItem(STORAGE_KEY);
	else localStorage.setItem(STORAGE_KEY, t);
	apply();
}

/** Follows system changes while "system" is chosen; returns a cleanup. */
export function watchSystemTheme(): () => void {
	apply();
	const m = media();
	if (!m) return () => {};
	const on = () => theme.value === 'system' && apply();
	m.addEventListener('change', on);
	return () => m.removeEventListener('change', on);
}
