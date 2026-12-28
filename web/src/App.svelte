<script lang="ts">
	import Icon from './lib/Icon.svelte';
	import Menu from './lib/Menu.svelte';
	import Tip from './lib/Tip.svelte';
	import { feederText } from './lib/feeder';
	import { ago } from './lib/format';
	import { app, link, route, start } from './lib/store.svelte';
	import Dest from './views/Dest.svelte';
	import Device from './views/Device.svelte';
	import Devices from './views/Devices.svelte';
	import Events from './views/Events.svelte';
	import Login from './views/Login.svelte';
	import Overview from './views/Overview.svelte';
	import Settings from './views/Settings.svelte';

	start();
	const s = $derived(app.state);
	const initials = $derived(
		(s?.user.name ?? '')
			.split(/\s+/)
			.filter(Boolean)
			.map((w, i, all) => (i === 0 || i === all.length - 1 ? w[0] : ''))
			.join('')
			.toUpperCase()
	);
	const tabs = $derived([
		{ view: 'overview', icon: 'flow', label: 'Übersicht', n: 0, also: 'dest' },
		{ view: 'devices', icon: 'devices', label: 'Geräte', n: 0, also: 'device' },
		{ view: 'events', icon: 'bell', label: 'Auffälliges', n: s?.open_events ?? 0, also: '' },
		{ view: 'settings', icon: 'settings', label: 'Einstellungen', n: 0, also: '' }
	] as const);
	function theme() {
		const d = document.documentElement;
		d.dataset.theme = d.dataset.theme === 'light' ? 'dark' : 'light';
		try {
			localStorage.setItem('theme', d.dataset.theme);
		} catch {
			// then only for this page
		}
	}
	async function signOut() {
		await fetch('/auth/logout', { method: 'POST' });
		app.login = true;
	}
</script>

<Tip />
{#if app.login}
	<Login />
{:else if !app.ready}
	<div class="login"><span class="sub">Lädt …</span></div>
{:else if !s}
	<div class="login"><div class="modal"><h1>Der Server antwortet nicht</h1><p>{app.stateError?.message}</p><button class="btn" onclick={() => location.reload()}>Noch einmal versuchen</button></div></div>
{:else}
	<div class="shell">
		{#if s.dev}<div class="banner dev" data-testid="dev-banner">ENTWICKLUNGSMODUS: ohne Anmeldung, nur auf diesem Rechner erreichbar.</div>{/if}
		{#if app.offline}<div class="banner warn" role="status">Keine Verbindung zum Server. Was hier steht, kann veraltet sein; es wird automatisch neu versucht.</div>{/if}
		{#if s.feeder.state !== 'ok'}<div class={['banner', s.feeder.state === 'never' ? 'warn' : 'bad']} role="status"><span>{feederText(s.feeder)}</span>{#if route.view !== 'settings'}<a class="lnk" href="#/settings">Zustand ansehen</a>{/if}</div>{/if}
		<div class="app">
			<header class="top">
				<a class="brand" href="#/overview"><Icon name="logo" size={18} /><span>phonehome</span></a>
				<div class="sp"></div>
				<button class="ibtn" title="Hell / Dunkel" aria-label="Hell / Dunkel" onclick={theme}><Icon name="moon" /></button>
				<Menu label="Menü" cls="me" title={s.user.name}>
					{#snippet button()}{initials || '?'}{/snippet}
					{#snippet children(close)}
						<div class="hint">{s.user.name} · Version {s.version}</div>
						<a class="row" href="#/settings" onclick={close}>Einstellungen</a>
						{#if !s.dev}<hr /><button class="row" onclick={signOut}>Abmelden</button>{/if}
					{/snippet}
				</Menu>
			</header>
			<nav aria-label="Bereiche">
				{#each tabs as t (t.view)}
					{const on = $derived(route.view === t.view || route.view === t.also)}
					<a href={link(t.view)} class={{ on }} aria-current={on ? 'page' : undefined}><Icon name={t.icon} size={16} /><span class="t">{t.label}</span><span class={['n', !t.n && 'none']} aria-label="{t.n} offen">{t.n > 99 ? '99+' : t.n}</span></a>
				{/each}
				<div class="foot">Router: Daten {ago(s.feeder.at)}</div>
			</nav>
			<main>
				{#key route.view + route.arg}
					{#if route.view === 'device'}<Device />
					{:else if route.view === 'devices'}<Devices />
					{:else if route.view === 'dest'}<Dest />
					{:else if route.view === 'events'}<Events />
					{:else if route.view === 'settings'}<Settings />
					{:else}<Overview />{/if}
				{/key}
			</main>
		</div>
	</div>
{/if}
