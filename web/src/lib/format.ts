import { app } from './store.svelte';
import type { Dest, Range } from './api';

const time = new Intl.DateTimeFormat('de-DE', { hour: '2-digit', minute: '2-digit' });
const date = new Intl.DateTimeFormat('de-DE', { day: '2-digit', month: '2-digit' });
const full = new Intl.DateTimeFormat('de-DE', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' });
const day = (d: Date) => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();

export const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

export function bytes(n: number | null | undefined): string {
	if (n == null) return '–';
	const units = ['B', 'kB', 'MB', 'GB', 'TB'];
	let i = 0;
	while (n >= 999.5 && i < 4) {
		n /= 1000;
		i++;
	}
	return `${n.toLocaleString('de-DE', { maximumFractionDigits: i && n < 9.95 ? 1 : 0 })} ${units[i]}`;
}
export function when(iso: string): string {
	const d = new Date(iso);
	const days = Math.round((day(new Date(app.now)) - day(d)) / 864e5);
	return `${days === 0 ? 'heute' : days === 1 ? 'gestern' : date.format(d)} ${time.format(d)}`;
}
export const stamp = (iso: string) => full.format(new Date(iso));
export const shortDay = (iso: string) => date.format(new Date(iso));
export const clock = (iso: string) => time.format(new Date(iso));
export function ago(iso: string | null): string {
	if (!iso) return 'noch nie';
	const s = Math.max(0, Math.round((app.now - Date.parse(iso)) / 1000));
	if (s < 90) return 'gerade eben';
	if (s < 5400) return `vor ${Math.round(s / 60)} min`;
	if (s < 172800) return `vor ${Math.round(s / 3600)} h`;
	return `vor ${Math.round(s / 86400)} Tagen`;
}

export const ranges: [Range, string][] = [
	['24h', '24 Std.'],
	['7d', '7 Tage'],
	['30d', '30 Tage'],
	['1y', '1 Jahr']
];
export const inRange = (r: Range) => ({ '24h': 'in 24 Stunden', '7d': 'in 7 Tagen', '30d': 'in 30 Tagen', '1y': 'in einem Jahr' })[r];

export const kinds: Record<string, [one: string, many: string]> = {
	speaker: ['Lautsprecher', 'Lautsprecher'],
	tv: ['Fernseher', 'Fernseher'],
	player: ['Mediaplayer', 'Mediaplayer'],
	console: ['Spielkonsole', 'Spielkonsolen'],
	appliance: ['Hausgerät', 'Hausgeräte'],
	camera: ['Kamera', 'Kameras'],
	network: ['Netzwerkgerät', 'Netzwerkgeräte'],
	thing: ['Sonstiges IoT-Gerät', 'Sonstige IoT-Geräte'],
	server: ['Server', 'Server und Container'],
	computer: ['Laptop / Computer', 'Laptops / Computer'],
	phone: ['Smartphone / Tablet', 'Smartphones / Tablets'],
	guest: ['Gast', 'Gäste'],
	unknown: ['Noch nicht zugeordnet', 'Noch nicht zugeordnet']
};
export const kindWord = (k: string) => kinds[k]?.[0] ?? 'Unbekannte Kategorie';
export const kindWords = (k: string) => kinds[k]?.[1] ?? 'Unbekannte Kategorie';
/** How an automatic kind came about. */
export const kindBy = (by: string) =>
	({ guest: 'Gästenetz', netbox: 'laut NetBox', model: 'erkannt am Modell', name: 'erkannt am Namen', vendor: 'erkannt am Hersteller', service: 'erkannt an seinen Diensten im Netz', random: 'zufällige MAC-Adresse', network: 'nach dem Netz' })[by] ?? '';
export const levelWord = (l: string) => ({ off: 'nicht erfassen', totals: 'nur Summen', services: 'Dienste' })[l] ?? l;

/** What a destination is called. Only the owner of the machine is known: then the name says so. */
export function destName(d: Pick<Dest, 'kind' | 'name'>): string {
	if (d.kind === 'operator') return `${d.name}, Dienst unbekannt`;
	return d.name;
}
export const grey = (d: Pick<Dest, 'kind'>) => d.kind !== 'service';
export function byWord(by: string): string {
	return (
		{ name: 'Name', net: 'Netz', asn: 'Betreiber des Netzes', port: 'Anschluss', operator: 'nur der Betreiber', ambiguous: 'mehrere Namen möglich' }[by] ?? 'nicht erkannt'
	);
}
export const className = (c: string | undefined) =>
	({ web: 'Web', quic: 'Web', dns: 'DNS', dot: 'DNS, verschlüsselt', ntp: 'Uhrzeit', mail: 'Mail', mqtt: 'MQTT', push: 'Push', ssh: 'SSH', telnet: 'Telnet', icmp: 'Ping', inbound: 'von außen geöffnet' })[c ?? ''] ?? 'anderer Anschluss';
let regions: Intl.DisplayNames | undefined;
export function country(code: string): string {
	regions ??= new Intl.DisplayNames('de', { type: 'region' });
	try {
		return regions.of(code) ?? code;
	} catch {
		return code;
	}
}
