<script lang="ts">
	import { t } from './lib/text';
	import Icon from './lib/Icon.svelte';
	import Menu from './lib/Menu.svelte';
	import Tip from './lib/Tip.svelte';
	import { feederText } from './lib/feeder';
	import { signOut } from './lib/api';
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
		{ view: 'overview', icon: 'flow', label: t.app.overview, n: 0, also: 'dest' },
		{ view: 'devices', icon: 'devices', label: t.common.devices, n: 0, also: 'device' },
		{ view: 'events', icon: 'bell', label: t.app.events, n: s?.open_events ?? 0, also: '' },
		{ view: 'settings', icon: 'settings', label: t.app.settings, n: 0, also: '' }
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
	async function leave() {
		await signOut().catch(() => {});
		app.login = true;
	}
</script>

<Tip />
{#if app.login}
	<Login />
{:else if !app.ready}
	<div class="login"><span class="sub">{t.common.loading}</span></div>
{:else if !s}
	<div class="login"><div class="modal"><h1>{t.app.noAnswer}</h1><p>{app.stateError?.message}</p><button class="btn" onclick={() => location.reload()}>{t.common.retry}</button></div></div>
{:else}
	<div class="shell">
		{#if s.dev}<div class="banner dev" data-testid="dev-banner">{t.app.dev}</div>{/if}
		{#if app.offline}<div class="banner warn" role="status">{t.app.offline}</div>{/if}
		{#if s.feeder.state !== 'ok'}<div class={['banner', s.feeder.state === 'never' ? 'warn' : 'bad']} role="status"><span>{feederText(s.feeder)}</span>{#if route.view !== 'settings'}<a class="lnk" href="#/settings">{t.common.seeState}</a>{/if}</div>{/if}
		<div class="app">
			<header class="top">
				<a class="brand" href="#/overview"><Icon name="logo" size={18} /><span>phonehome</span></a>
				<div class="sp"></div>
				<button class="ibtn" title={t.app.theme} aria-label={t.app.theme} onclick={theme}><Icon name="moon" /></button>
				<Menu label={t.app.menu} cls="me" title={s.user.name}>
					{#snippet button()}{initials || '?'}{/snippet}
					{#snippet children(close)}
						<div class="hint">{s.user.name} · {t.settings.version} {s.version}</div>
						<a class="row" href="#/settings" onclick={close}>{t.app.settings}</a>
						{#if !s.dev}<hr /><button class="row" onclick={leave}>{t.app.signOut}</button>{/if}
					{/snippet}
				</Menu>
			</header>
			<nav aria-label={t.app.areas}>
				{#each tabs as x (x.view)}
					{const on = $derived(route.view === x.view || route.view === x.also)}
					<a href={link(x.view)} class={{ on }} aria-current={on ? 'page' : undefined}><Icon name={x.icon} size={16} /><span class="t">{x.label}</span><span class={['n', !x.n && 'none']} aria-label={t.app.open(x.n)}>{x.n > 99 ? '99+' : x.n}</span></a>
				{/each}
				<div class="foot">{t.app.router(ago(s.feeder.at))}</div>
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
