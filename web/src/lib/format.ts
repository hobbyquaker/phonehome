import { lang, locale, t } from './text';
import { app } from './store.svelte';
import type { Dest, Range } from './api';

const time = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' });
// 28.12. in German; English writes the month as a word, because 01/02 is read in two ways.
const short = lang === 'de' ? ({ day: '2-digit', month: '2-digit' } as const) : ({ day: 'numeric', month: 'short' } as const);
const date = new Intl.DateTimeFormat(locale, short);
const full = new Intl.DateTimeFormat(locale, { ...short, year: 'numeric', hour: '2-digit', minute: '2-digit' });
const day = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();

export function bytes(n: number | null | undefined): string {
	if (n == null) return '–';
	const units = ['B', 'kB', 'MB', 'GB', 'TB'];
	let i = 0;
	while (n >= 999.5 && i < 4) {
		n /= 1000;
		i++;
	}
	return `${n.toLocaleString(locale, { maximumFractionDigits: i && n < 9.95 ? 1 : 0 })} ${units[i]}`;
}
export function when(iso: string): string {
	const d = new Date(iso);
	const days = Math.round((day(new Date(app.now)) - day(d)) / 864e5);
	return `${days === 0 ? t.time.today : days === 1 ? t.time.yesterday : date.format(d)} ${time.format(d)}`;
}
export const stamp = (iso: string) => full.format(new Date(iso));
export const shortDay = (iso: string) => date.format(new Date(iso));
export const clock = (iso: string) => time.format(new Date(iso));
export function ago(iso: string | null): string {
	if (!iso) return t.time.never;
	const s = Math.max(0, Math.round((app.now - Date.parse(iso)) / 1000));
	if (s < 90) return t.time.now;
	if (s < 5400) return t.time.minutes(Math.round(s / 60));
	if (s < 172800) return t.time.hours(Math.round(s / 3600));
	return t.time.days(Math.round(s / 86400));
}

export const ranges = Object.entries(t.time.ranges) as [Range, string][];
export const inRange = (r: Range) => t.time.within[r];
export const number = (n: number) => n.toLocaleString(locale);
export const percent = (part: number) => t.common.percent(Math.round(part * 100));

export const kinds: Record<string, string[]> = t.kinds;
export const kindWord = (k: string) => kinds[k]?.[0] ?? t.words.unknownKind;
export const kindWords = (k: string) => kinds[k]?.[1] ?? t.words.unknownKind;
/** A word for what the server says; nothing for what this page does not know yet. */
const word = (list: Record<string, string>, key: string | undefined) => list[key ?? ''] as string | undefined;
/** How an automatic kind came about. */
export const kindBy = (by: string) => word(t.words.kindBy, by) ?? '';
export const levelWord = (l: string) => word(t.words.levels, l) ?? l;

/** What a destination is called. Only the owner of the machine is known: then the name says so. */
export function destName(d: Pick<Dest, 'kind' | 'name'>): string {
	if (d.kind === 'operator') return t.words.onlyOperator(d.name);
	return d.name;
}
export const grey = (d: Pick<Dest, 'kind'>) => d.kind !== 'service';
export const byWord = (by: string) => word(t.words.by, by) ?? t.words.notRecognised;
export const className = (c: string | undefined) => word(t.words.classes, c) ?? t.words.otherPort;
let regions: Intl.DisplayNames | undefined;
export function country(code: string): string {
	regions ??= new Intl.DisplayNames(locale, { type: 'region' });
	try {
		return regions.of(code) ?? code;
	} catch {
		return code;
	}
}
