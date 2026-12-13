import { locales, type Locale, type MessageKey } from './messages.ts';

const STORAGE_KEY = 'hs-panel.locale';

function initial(): Locale {
	const saved = typeof localStorage !== 'undefined' ? localStorage.getItem(STORAGE_KEY) : null;
	if (saved && saved in locales) return saved as Locale;
	const nav = typeof navigator !== 'undefined' ? navigator.language.slice(0, 2) : 'en';
	return nav in locales ? (nav as Locale) : 'en';
}

export const i18n = $state({ locale: initial() });

export function setLocale(l: Locale) {
	i18n.locale = l;
	localStorage.setItem(STORAGE_KEY, l);
	document.documentElement.lang = l;
}

/** Translate a key in the current locale. Reactive inside components. */
export function t(key: MessageKey): string {
	return locales[i18n.locale][key];
}

export const availableLocales = Object.keys(locales) as Locale[];

/** Translate with {placeholders}. */
export function tf(key: MessageKey, vars: Record<string, string | number>): string {
	return t(key).replace(/\{(\w+)\}/g, (_, k) => String(vars[k] ?? ''));
}
