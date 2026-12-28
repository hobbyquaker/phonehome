// The language of the page. It is settled once, before anything is drawn; another choice loads the page again.
import { de, type Messages } from './de';
import { en } from './en';

export type Lang = 'de' | 'en';
/** Each in its own language, so that whoever is lost finds the way back. */
export const languages: [Lang, string][] = [
	['en', 'English'],
	['de', 'Deutsch']
];

const place = 'language';
function find(): Lang {
	try {
		const chosen = localStorage.getItem(place);
		if (chosen === 'de' || chosen === 'en') return chosen;
	} catch {
		// Not allowed to look: what the browser prefers.
	}
	return /^de\b/i.test(navigator.languages?.[0] ?? navigator.language) ? 'de' : 'en';
}
export const lang = find();
export const locale = lang === 'de' ? 'de-DE' : 'en-GB';
export const t: Messages = lang === 'de' ? de : en;
document.documentElement.lang = lang;

export function setLang(l: Lang) {
	try {
		localStorage.setItem(place, l);
	} catch {
		return; // it would be forgotten by the reload
	}
	location.reload();
}
