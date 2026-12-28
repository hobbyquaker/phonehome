// The types of the server's answers, and how to ask for them.
import { lang, t, type Lang } from './text';

export type Range = '24h' | '7d' | '30d' | '1y';
export type Level = 'off' | 'totals' | 'services';

export interface Feeder {
	state: 'ok' | 'late' | 'never' | 'not_counting' | 'error';
	at: string | null;
	clock: boolean;
	status: {
		version: string;
		events: boolean;
		names: boolean;
		entries: number;
		uncounted: number;
		round_ms: number;
		skipped: number;
		aborted: number;
		failed: number;
		lost_events: number;
		lost_names: number;
		lost_reports: number;
		error?: string;
		mem_kb: number;
	};
}
export interface State {
	user: { username: string; name: string };
	dev: boolean;
	version: string;
	feeder: Feeder;
	open_events: number;
	learning: boolean;
	learning_until: string | null;
	/** Devices with details. */
	things: number;
}
export interface Device {
	id: number;
	name: string;
	name_from: 'page' | 'netbox' | 'mdns' | 'dhcp' | 'vendor' | 'mac';
	own_name: string;
	kind: string;
	auto: boolean;
	kind_by: string;
	vendor: string;
	model: string;
	level: Level;
	mac: string;
	random: boolean;
	ip: string;
	net: string;
	role: string;
	link: string;
	hardware: string;
	location: string;
	dns: string;
	first_seen: string;
	last_seen: string;
	up: number;
	down: number;
	usual_up: number | null;
}
export interface Dest {
	id: number;
	kind: 'service' | 'operator' | 'unknown' | 'total';
	name: string;
	resolver: boolean;
}
export interface Flow {
	device: number;
	dest: number;
	up: number;
	down: number;
	conns: number;
}
export interface Overview {
	range: Range;
	from: string;
	covered: number;
	devices: Device[];
	dests: Record<string, Dest>;
	flows: Flow[];
	usual: { up: [number, number]; down: [number, number] } | null;
	totals: Record<string, [number, number]>;
	kinds: Record<string, number>;
}
export interface Contact extends Dest {
	by: string;
	operators: string[];
	countries: string[];
	first_seen: string;
	up: number;
	down: number;
	hosts: number;
}
export interface Series {
	dest: number;
	up: number[];
	down: number[];
}
export interface OneDevice {
	range: Range;
	device: Device;
	starts: string[];
	covered: number[];
	series: Series[];
	dests: Contact[];
	unnamed: { net: string; class: string; host: string; up: number; down: number; last_seen: string }[];
}
export interface Hosts {
	hosts: { names: string[]; up: number; down: number; last: string; devices: number }[];
	from: string;
	rest: { up: number; down: number };
	days: number;
}
export interface Item {
	dest: string;
	net?: string;
	hosts?: string[];
	country?: string;
	class?: string;
	up: number;
	known?: boolean;
	/** A DNS server that never answered. */
	silent?: boolean;
}
export interface Finding {
	id: number;
	rule: string;
	device: Device;
	at: string;
	last: string;
	ok: boolean;
	learning: boolean;
	message: '' | 'sent' | 'held';
	data: { net?: string; up?: number; usual?: number; items?: Item[]; top?: string; before?: string };
}
export interface RuleSet {
	notify: Record<string, boolean>;
	upload_factor: number;
	upload_min_mb: number;
}
export interface Netbox {
	on: boolean;
	url: string;
	ca: string;
	/** The token itself is never told. */
	has_token: boolean;
	/** Set on the server: only to be read here. */
	fixed: boolean;
	fixed_roles: boolean;
	roles: { role: string; kind: string; entries: number }[];
	entries: number;
	at: string | null;
	error: string;
}
export interface Settings {
	kinds: { kind: string; level: Level; default: Level; devices: number }[];
	rules: RuleSet;
	rule_order: string[];
	size: number;
	max_size: number;
	host_days: number;
	operators: { networks: number; at: string | null; configured: boolean; error: string };
	netbox: Netbox;
	access: Access[];
	/** Of messages and of the names for dashboards; the page has its own. */
	language: Lang;
	channels: { name: string; to: string }[];
	messages: { id: number; channel: string; title: string; state: 'waiting' | 'sent' | 'failed'; error: string; created_at: string }[];
}

/** A key for dashboards. */
export interface Access {
	id: number;
	name: string;
	/** Sums of the house, every device too, or those listed in PH_READ_DEVICES. */
	scope: 'dests' | 'devices' | 'listed';
	/** Set on the server; its last use is known since the start only. */
	fixed: boolean;
	created: string | null;
	used: string | null;
}

export class ApiError extends Error {
	constructor(
		readonly status: number,
		readonly code: string,
		message: string,
		readonly fields: Record<string, string> = {},
		readonly detail = ''
	) {
		super(message);
	}
}

let signedOut = () => {};
export function onSignedOut(f: () => void) {
	signedOut = f;
}

async function json<T>(method: string, address: string, body?: unknown): Promise<T> {
	let r: Response;
	try {
		r = await fetch(address, {
			method,
			headers: { 'Accept-Language': lang, ...(body !== undefined && { 'Content-Type': 'application/json' }) },
			body: body === undefined ? undefined : JSON.stringify(body)
		});
	} catch {
		throw new ApiError(0, 'offline', t.app.noAnswer + '.');
	}
	if (r.ok) return r.status === 204 ? (undefined as T) : r.json();
	if (r.status === 401) signedOut();
	const e = await r.json().then(
		(x) => x.error,
		() => null
	);
	throw new ApiError(r.status, e?.code ?? 'http', e?.message ?? t.app.httpError(r.status), e?.fields ?? {}, e?.detail ?? '');
}

export const get = <T>(path: string) => json<T>('GET', '/api/' + path);
export const post = <T>(path: string, body: unknown = {}) => json<T>('POST', '/api/' + path, body);
export const put = <T>(path: string, body: unknown) => json<T>('PUT', '/api/' + path, body);
export const del = <T>(path: string) => json<T>('DELETE', '/api/' + path);
/** The way in: the account at a provider, or the one password of this server. */
export const signInWay = () => json<{ mode: 'oidc' | 'password' }>('GET', '/auth/mode');
export const signIn = (username: string, password: string) => json<void>('POST', '/auth/password', { username, password });
export const signOut = () => json<void>('POST', '/auth/logout');
export const asError = (e: unknown) => (e instanceof ApiError ? e : new ApiError(0, 'internal', String(e)));
