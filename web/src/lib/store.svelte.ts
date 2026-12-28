// What all views share: who is signed in, the state of the feeder, the address.
import { ApiError, asError, get, onSignedOut, type Range, type State } from './api';

export const app = $state({
	ready: false,
	login: false,
	loginError: new URLSearchParams(location.search).get('login_error') ?? '',
	state: null as State | null,
	stateError: null as ApiError | null,
	/** The stream is gone: what the page shows may be old. */
	offline: false,
	now: Date.now(),
	/** Counts up when something changed; views read again. */
	tick: 0
});

export const phone = $state({ on: matchMedia('(max-width: 820px)').matches });
matchMedia('(max-width: 820px)').addEventListener('change', (e) => (phone.on = e.matches));

// Addresses look like #/device/12?range=30d.
function parse() {
	const [path, query] = location.hash.replace(/^#\/?/, '').split('?');
	const [view, ...rest] = path.split('/');
	return { view: view || 'overview', arg: decodeURIComponent(rest.join('/')), query: Object.fromEntries(new URLSearchParams(query)) as Record<string, string> };
}
export const route = $state(parse());
addEventListener('hashchange', () => Object.assign(route, parse()));

/** Changes a choice in the address without a new entry in the browser's history. */
export function choose(key: string, value: string) {
	const q = new URLSearchParams({ ...route.query, [key]: value });
	history.replaceState(null, '', `#/${route.view}${route.arg ? '/' + route.arg : ''}?${q}`);
	Object.assign(route, parse());
}
export const range = (): Range => (['24h', '30d', '1y'].includes(route.query.range) ? (route.query.range as Range) : '7d');
export const direction = (): 'up' | 'down' => (route.query.dir === 'down' ? 'down' : 'up');
export const link = (view: string, arg: number | string = '') => `#/${view}${arg === '' ? '' : '/' + arg}?range=${range()}${direction() === 'down' ? '&dir=down' : ''}`;

export async function loadState() {
	try {
		app.state = await get<State>('state');
		app.stateError = null;
		app.login = false;
	} catch (e) {
		app.stateError = asError(e);
	}
	app.ready = true;
}

/** Data that is read again when something changed, at most every five seconds, and keeps the old while it reads. */
export function loader<T>(path: () => string) {
	const box = $state({ data: null as T | null, error: null as ApiError | null, path: '' });
	let last = 0;
	let shown = ''; // the same as box.path, but reading it starts nothing
	let timer: ReturnType<typeof setTimeout> | undefined;
	let turn = 0;
	async function read(p: string) {
		const mine = ++turn;
		last = Date.now();
		try {
			const d = await get<T>(p);
			if (mine !== turn) return;
			shown = p;
			Object.assign(box, { data: d, error: null, path: p });
		} catch (e) {
			if (mine === turn) box.error = asError(e);
		}
	}
	$effect(() => {
		const p = path();
		void app.tick;
		clearTimeout(timer);
		timer = setTimeout(() => read(p), p === shown ? Math.max(0, last + 5000 - Date.now()) : 0);
		return () => clearTimeout(timer);
	});
	return {
		get data() {
			return box.data;
		},
		get error() {
			return box.error;
		},
		/** The data belong to another choice than the present one. */
		get old() {
			return box.path !== path();
		},
		again: () => read(path())
	};
}

let stream: EventSource | null = null;
let retry: ReturnType<typeof setTimeout> | undefined;
function connect() {
	clearTimeout(retry);
	stream?.close();
	const s = (stream = new EventSource('/api/stream'));
	const changed = () => {
		app.tick++;
		loadState();
	};
	s.onopen = () => {
		app.offline = false;
		changed(); // what happened in between is in no message
	};
	s.onmessage = changed;
	s.onerror = () => {
		app.offline = true;
		if (s.readyState !== EventSource.CLOSED) return; // the browser tries again by itself
		retry = setTimeout(async () => {
			await loadState();
			if (!app.login) connect();
		}, 3000);
	};
}

onSignedOut(() => {
	app.login = true;
	app.ready = true;
	stream?.close();
});

export async function start() {
	setInterval(() => (app.now = Date.now()), 5000);
	if (app.loginError) history.replaceState(null, '', location.pathname + location.hash);
	await loadState();
	if (!app.login) connect();
}
