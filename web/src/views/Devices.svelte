<script lang="ts">
	import EditDevice from '../lib/EditDevice.svelte';
	import type { Device } from '../lib/api';
	import { columns, fitting, loadChoice, nameColumn, saveChoice, widthOf, type Choice, type Column } from '../lib/columns';
	import EditColumns from '../lib/EditColumns.svelte';
	import { inRange, kindWord, plural, ranges } from '../lib/format';
	import Kind from '../lib/Kind.svelte';
	import KindFilter, { remembered } from '../lib/KindFilter.svelte';
	import Icon from '../lib/Icon.svelte';
	import Notice from '../lib/Notice.svelte';
	import Seg from '../lib/Seg.svelte';
	import { choose, link, loader, phone, range, route } from '../lib/store.svelte';
	import { go } from '../lib/nav';
	const l = loader<{ devices: Device[] }>(() => `devices?range=${range()}`);
	let edit = $state<Device | null>(null);
	const q = $derived((route.query.q ?? '').toLowerCase());
	const hidden = remembered('devices-hidden');
	const counts = $derived.by(() => {
		const n: Record<string, number> = {};
		for (const d of l.data?.devices ?? []) n[d.kind] = (n[d.kind] ?? 0) + 1;
		return n;
	});
	let room = $state(0);
	let own = $state(loadChoice());
	let choosing = $state(false);
	const choice = $derived<Choice>(own ?? { order: columns.map((c) => c.key), shown: fitting(room, phone.on) });
	const shown = $derived([nameColumn, ...choice.order.filter((k) => choice.shown.includes(k)).map((k) => columns.find((c) => c.key === k)!)]);
	const wide = $derived(shown.reduce((sum, c) => sum + widthOf(c, phone.on), 0));
	// In the address: "name" upwards, "-name" downwards. Without: what has no kind yet first, then who sends most.
	const down = $derived((route.query.sort ?? '').startsWith('-'));
	const sorted = $derived(shown.find((c) => c.key === (route.query.sort ?? '').replace(/^-/, '')));
	const order = $derived((a: Device, b: Device) =>
		sorted ? (down ? -1 : 1) * sorted.by(a, b) || nameColumn.by(a, b) || a.id - b.id : Number(b.kind === 'unknown') - Number(a.kind === 'unknown') || b.up - a.up
	);
	const sort = (c: Column) => choose('sort', ((c === sorted ? !down : c.desc) ? '-' : '') + c.key);
	const list = $derived(
		(l.data?.devices ?? [])
			.filter((d) => !hidden.list.includes(d.kind) && (!q || [d.name, d.mac, d.ip, d.net, d.dns, d.hardware, d.model, d.location, d.vendor, d.role, kindWord(d.kind)].some((x) => x.toLowerCase().includes(q))))
			.sort(order)
	);
	const open = $derived((l.data?.devices ?? []).filter((d) => d.kind === 'unknown').length);
</script>

<div class="bar">
	<h1>Geräte</h1>
	<span class="chip">{l.data ? list.length : '…'}</span>
	<div class="sp"></div>
	<Seg label="Zeitraum" value={range()} options={ranges} onpick={(v) => choose('range', v)} />
</div>
<div class={['page', l.old && 'old']}>
	<Notice error={l.error} retry={l.again} />
	<div class="tools">
		<input class="inp" type="search" placeholder="Name, Adresse, Netz …" aria-label="Geräte filtern" value={route.query.q ?? ''} oninput={(e) => choose('q', e.currentTarget.value)} />
		<KindFilter {counts} hidden={hidden.list} onchange={(h) => (hidden.list = h)} />
		<button class="btn" onclick={() => (choosing = true)}><Icon name="columns" />Spalten</button>
		<span class="sub">{open ? `${plural(open, 'Gerät ist', 'Geräte sind')} noch nicht eingeordnet, davon gibt es nur Summen.` : ''}</span>
	</div>
	{#if l.data}
		{#if list.length}
			<div class="card flush"><div class="scroll" bind:clientWidth={room}>
				<table class="fix all" style:min-width="{wide}px">
					<thead><tr>
						{#each shown as c (c.key)}
							<th class={{ n: c.cls?.split(' ')[0] === 'n' }} style:width={c === nameColumn ? undefined : `${widthOf(c, phone.on)}px`} title={c.range ? inRange(range()) : undefined} aria-sort={c === sorted ? (down ? 'descending' : 'ascending') : undefined}>
								<button class={['sort', c === sorted && 'on']} onclick={() => sort(c)}><span>{c.label}</span><i aria-hidden="true">{c === sorted && !down ? '▲' : '▼'}</i></button>
							</th>
						{/each}
					</tr></thead>
					<tbody>
						{#each list as d (d.id)}
							<tr class="go" onclick={() => go(link('device', d.id))}>
								{#each shown as c (c.key)}
									{#if c.key === 'name'}<td title={d.name}><a href={link('device', d.id)}>{d.name}</a></td>
									{:else if c.key === 'kind'}<td><Kind kind={d.kind} onclick={(e) => (e.stopPropagation(), (edit = d))} /></td>
									{:else}<td class={c.cls} title={c.value(d)}>{c.value(d) || '–'}</td>{/if}
								{/each}
							</tr>
						{/each}
					</tbody>
				</table>
			</div></div>
		{:else if l.data.devices.length}<div class="empty"><h1>Nichts passt zum Filter</h1><button class="btn" onclick={() => (choose('q', ''), (hidden.list = []))}>Filter leeren</button></div>
		{:else}<div class="empty"><h1>Noch kein Gerät</h1><p>Geräte erscheinen von selbst, sobald der Zähler auf dem Router Daten schickt.</p><a class="btn" href="#/settings">Zustand ansehen</a></div>{/if}
	{:else if !l.error}<p class="sub">Lädt …</p>{/if}
</div>
{#if edit}<EditDevice device={edit} onclose={() => (edit = null)} />{/if}
{#if choosing}<EditColumns {choice} own={own !== null} onchange={(c) => (saveChoice(c), (own = c))} onclose={() => (choosing = false)} />{/if}
