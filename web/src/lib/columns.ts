// The columns of the table of devices, and which of them this browser shows. The name is always there and always first.
import { lang, t } from './text';
import type { Device } from './api';
import { bytes, kindWord, levelWord, when } from './format';

const text = new Intl.Collator(lang, { numeric: true, sensitivity: 'base' }).compare;
const levels = ['off', 'totals', 'services'];
const words = (f: (d: Device) => string) => ({ value: f, by: (a: Device, b: Device) => Number(!f(a)) - Number(!f(b)) || text(f(a), f(b)) });

export interface Column {
	key: string;
	label: string;
	width: number;
	/** Width on a phone, if it is another one. */
	small?: number;
	cls?: string;
	range?: boolean;
	/** The first click puts the largest or newest on top. */
	desc?: boolean;
	value: (d: Device) => string;
	by: (a: Device, b: Device) => number;
}
export const nameColumn: Column = { key: 'name', label: t.common.device, width: 200, small: 120, ...words((d) => d.name) };
export const columns: Column[] = [
	{ key: 'kind', label: t.common.category, width: 192, small: 128, ...words((d) => kindWord(d.kind)) },
	{ key: 'dns', label: t.common.dns, width: 230, cls: 'sub', ...words((d) => d.dns) },
	{ key: 'ip', label: t.common.ip, width: 120, cls: 'mono sub', ...words((d) => d.ip) },
	{ key: 'mac', label: t.common.mac, width: 145, cls: 'mono sub', ...words((d) => d.mac) },
	{ key: 'net', label: t.common.net, width: 100, cls: 'sub', ...words((d) => d.net) },
	{ key: 'type', label: t.common.type, width: 190, cls: 'sub', ...words((d) => d.hardware || d.model) },
	{ key: 'location', label: t.common.place, width: 120, cls: 'sub', ...words((d) => d.location) },
	{ key: 'role', label: t.facts.roleNetbox, width: 130, cls: 'sub', ...words((d) => d.role) },
	{ key: 'vendor', label: t.columns.vendor, width: 190, cls: 'sub', ...words((d) => d.vendor) },
	{ key: 'level', label: t.common.stored, width: 110, cls: 'sub', desc: true, value: (d) => levelWord(d.level), by: (a, b) => levels.indexOf(a.level) - levels.indexOf(b.level) },
	{ key: 'up', label: t.common.sent, width: 92, small: 82, cls: 'n', range: true, desc: true, value: (d) => bytes(d.up), by: (a, b) => a.up - b.up },
	{ key: 'down', label: t.common.received, width: 92, small: 82, cls: 'n', range: true, desc: true, value: (d) => bytes(d.down), by: (a, b) => a.down - b.down },
	{ key: 'first', label: t.columns.first, width: 120, cls: 'n sub', desc: true, value: (d) => when(d.first_seen), by: (a, b) => Date.parse(a.first_seen) - Date.parse(b.first_seen) },
	{ key: 'seen', label: t.common.last, width: 120, cls: 'n sub', desc: true, value: (d) => when(d.last_seen), by: (a, b) => Date.parse(a.last_seen) - Date.parse(b.last_seen) }
];
export const widthOf = (c: Column, phone: boolean) => (phone && c.small) || c.width;

// Without a choice: as many as fit, the most important first.
const important = ['kind', 'up', 'seen', 'down', 'ip', 'dns', 'mac', 'type', 'location', 'net', 'level', 'vendor', 'role', 'first'];
export function fitting(room: number, phone: boolean): string[] {
	let left = room - widthOf(nameColumn, phone);
	const out: string[] = [];
	for (const key of important) {
		left -= widthOf(columns.find((c) => c.key === key)!, phone);
		if (left < 0) break;
		out.push(key);
	}
	return out;
}

/** The choice: all columns in their order, and those that show. */
export interface Choice {
	order: string[];
	shown: string[];
}
const place = 'device-columns';
export function loadChoice(): Choice | null {
	try {
		const c = JSON.parse(localStorage.getItem(place) ?? 'null');
		const known = (l: unknown): string[] => [...new Set(l as string[])].filter((k) => columns.some((x) => x.key === k));
		if (!c) return null;
		const order = known(c.order);
		return { order: [...order, ...columns.map((x) => x.key).filter((k) => !order.includes(k))], shown: known(c.shown) };
	} catch {
		return null;
	}
}
export function saveChoice(c: Choice | null) {
	try {
		if (c) localStorage.setItem(place, JSON.stringify(c));
		else localStorage.removeItem(place);
	} catch {
		// Not allowed to store anything: it holds until the page is closed.
	}
}
