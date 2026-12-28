<script lang="ts">
	import Bars, { type Stack } from '../lib/Bars.svelte';
	import EditDevice from '../lib/EditDevice.svelte';
	import HostList from '../lib/HostList.svelte';
	import Kind from '../lib/Kind.svelte';
	import Icon from '../lib/Icon.svelte';
	import type { OneDevice } from '../lib/api';
	import { bytes, byWord, className, country, destName, grey, inRange, kindWord, ranges, stamp, when, kindBy } from '../lib/format';
	import Notice from '../lib/Notice.svelte';
	import Seg from '../lib/Seg.svelte';
	import { choose, link, loader, phone, range, route } from '../lib/store.svelte';

	const l = loader<OneDevice>(() => `devices/${Number(route.arg)}?range=${range()}`);
	const o = $derived(l.data);
	let edit = $state(false);
	const open = $derived(Number(route.query.open ?? 0));

	// A colour belongs to a service as long as the page of this device is open, whatever its rank becomes.
	const slots: Record<number, number> = {};
	const chart = $derived.by(() => {
		if (!o) return null;
		const named = o.dests.filter((d) => !grey(d));
		const share = (d: { up: number; down: number }) => Math.max(d.up / (o.device.up || 1), d.down / (o.device.down || 1));
		const top = [...named].sort((a, b) => share(b) - share(a)).slice(0, 4);
		for (const id in slots) if (!top.some((d) => d.id === Number(id))) delete slots[id];
		for (const d of top) slots[d.id] ??= [1, 2, 3, 4].find((n) => !Object.values(slots).includes(n))!;
		const list = [...top].sort((a, b) => slots[a.id] - slots[b.id]);
		const empty = () => o.starts.map(() => 0);
		const others = { up: empty(), down: empty() },
			unknown = { up: empty(), down: empty() };
		for (const s of o.series) {
			if (slots[s.dest]) continue;
			const to = named.some((d) => d.id === s.dest) ? others : unknown;
			s.up.forEach((v, i) => (to.up[i] += v));
			s.down.forEach((v, i) => (to.down[i] += v));
		}
		const build = (dir: 'up' | 'down'): Stack[] => [
			...list.map((d) => ({ key: d.id, name: d.name, color: `var(--s${slots[d.id]})`, values: o.series.find((s) => s.dest === d.id)![dir] })),
			...(named.length > list.length ? [{ key: -1, name: 'weitere Dienste', color: 'var(--s5)', values: others[dir] }] : []),
			...(o.dests.some(grey) ? [{ key: -2, name: o.device.level === 'services' ? 'nur Betreiber bekannt' : 'nicht aufgeschlüsselt', color: 'var(--rest)', values: unknown[dir] }] : [])
		];
		return { up: build('up'), down: build('down') };
	});
	const per = $derived(range() === '24h' ? 'pro Stunde' : range() === '1y' ? 'pro Woche' : 'pro Tag');
	const rows = $derived((o?.dests ?? []).filter((d) => d.kind !== 'total'));
	const toggle = (id: number) => choose('open', open === id ? '' : String(id));
</script>

<div class="bar">
	<a class="ibtn" href={link('devices')} aria-label="Zu allen Geräten" title="Zu allen Geräten"><Icon name="back" /></a>
	<h1 title={o?.device.name}>{o?.device.name ?? '…'}</h1>
	{#if o}<Kind kind={o.device.kind} /><span class="chip hide">{o.device.net}</span>{/if}
	<button class="btn" disabled={!o} onclick={() => (edit = true)}><Icon name="pencil" size={12} />Einordnen</button>
	<div class="sp"></div>
	<Seg label="Zeitraum" value={range()} options={ranges} onpick={(v) => choose('range', v)} />
</div>
<div class={['page', l.old && 'old']}>
	<Notice error={l.error} retry={l.error?.status === 404 ? undefined : l.again} />
	{#if o && chart}
		{#if o.device.level !== 'services'}
			<div class="note info">
				<div>{o.device.kind === 'unknown' ? 'Dieses Gerät ist noch nicht eingeordnet. Bis dahin zählt es wie das Gerät einer Person: Es gibt nur Summen, keine Ziele.' : 'Von Geräten dieser Kategorie werden nur Summen gespeichert, keine Ziele.'}</div>
				<button class="btn" onclick={() => (edit = true)}>Einordnen</button>
			</div>
		{/if}
		<div class="card">
			<div class="hd"><h2>Gesendet {per}</h2><span class="sub">{bytes(o.device.up)} {inRange(o.range)}</span></div>
			<div class="lg">{#each chart.up as s (s.key)}<span><i style:background={s.color}></i>{s.name}</span>{/each}{#if o.covered.some((c) => c < 0.5)}<span><i class="gap"></i>nicht gezählt</span>{/if}</div>
			<Bars starts={o.starts} covered={o.covered} stacks={chart.up} range={o.range} label="Gesendet {per}" />
		</div>
		<div class="card">
			<div class="hd"><h2>Empfangen {per}</h2><span class="sub">{bytes(o.device.down)} {inRange(o.range)}, eigene Skala, gleiche Farben</span></div>
			<Bars starts={o.starts} covered={o.covered} stacks={chart.down} range={o.range} height={170} label="Empfangen {per}" />
		</div>
		{#if o.device.level === 'services'}
			<div class="card">
				<div class="hd"><h2>Wohin</h2><span class="sub">{inRange(o.range)}. Aufklappen zeigt die Namen der Gegenstellen.</span></div>
				{#if rows.length}
					<table class="fix where">
						<thead><tr><th>Dienst</th><th class="n">Gesendet</th><th class="n">Empfangen</th><th class="hide">Erkannt an</th><th class="hide">Land</th><th class="n hide">Zuerst gesehen</th></tr></thead>
						<tbody>
							{#each rows as d (d.id)}
								<tr class="go" onclick={() => toggle(d.id)}>
									<td title={destName(d)}><button class={['fold', open === d.id && 'on']} aria-expanded={open === d.id} onclick={(e) => (e.stopPropagation(), toggle(d.id))}><Icon name="right" size={12} /><span>{destName(d)}</span></button></td>
									<td class="n">{bytes(d.up)}</td><td class="n">{bytes(d.down)}</td>
									<td class="hide sub" title={d.operators.length ? `Netz von ${d.operators.join(', ')}` : ''}>{byWord(d.by)}</td>
									<td class="hide sub" title={d.countries.map(country).join(', ')}>{d.countries.length ? d.countries.map(country).join(', ') : '–'}</td>
									<td class="n hide sub">{d.first_seen.startsWith('0001') ? '–' : when(d.first_seen)}</td>
								</tr>
								{#if open === d.id}<tr class="inner"><td colspan={phone.on ? 3 : 6}><HostList dest={d.id} device={o.device.id} /><a class="lnk" href={link('dest', d.id)}>Wer spricht noch mit {d.name}?</a></td></tr>{/if}
							{/each}
						</tbody>
					</table>
				{:else}<p class="sub">In diesem Zeitraum nichts.</p>{/if}
			</div>
			{#if o.unnamed.length}
				<div class="card">
					<div class="hd"><h2>Unbekannte Netze</h2><span class="sub">der letzten sieben Tage: Weder Dienst noch Betreiber sind bekannt.</span></div>
					<table class="fix where">
						<thead><tr><th>Netz</th><th class="n">Gesendet</th><th class="n">Empfangen</th><th class="hide">Verkehr</th><th class="hide">Name</th><th class="n hide">Zuletzt</th></tr></thead>
						<tbody>{#each o.unnamed as u (u.net + u.class)}<tr><td class="mono">{u.net}</td><td class="n">{bytes(u.up)}</td><td class="n">{bytes(u.down)}</td><td class="hide sub">{className(u.class)}</td><td class="hide mono" title={u.host}>{u.host || '–'}</td><td class="n hide sub">{when(u.last_seen)}</td></tr>{/each}</tbody>
					</table>
				</div>
			{/if}
		{/if}
		<div class="card">
			<div class="hd"><h2>Gerät</h2></div>
			<dl>
				<dt>MAC-Adresse</dt><dd class="mono">{o.device.mac}{#if o.device.random}<span class="chip">selbst vergeben</span>{/if}</dd>
				{#if o.device.vendor}<dt>Hersteller</dt><dd>{o.device.vendor}</dd>{/if}
				{#if o.device.model}<dt>Modell</dt><dd>{o.device.model}</dd>{/if}
				<dt>Adresse</dt><dd class="mono">{o.device.ip || '–'}</dd>
				{#if o.device.dns}<dt>DNS-Name</dt><dd class="mono">{o.device.dns}</dd>{/if}
				<dt>Netz</dt><dd>{o.device.net}</dd>
				{#if o.device.hardware}<dt>Gerätetyp</dt><dd>{o.device.hardware}</dd>{/if}
				{#if o.device.location}<dt>Standort</dt><dd>{o.device.location}</dd>{/if}
				<dt>Name aus</dt><dd>{{ page: 'dieser Seite', netbox: 'NetBox', mdns: 'dem Gerät selbst (mDNS)', dhcp: 'dem DHCP', vendor: 'dem Hersteller der Netzwerkkarte', mac: 'nichts, das ist die MAC-Adresse' }[o.device.name_from]}{#if o.device.link}, <a class="lnk" href={o.device.link} target="_blank" rel="noreferrer">in NetBox ansehen</a>{/if}</dd>
				<dt>Kategorie</dt><dd>{kindWord(o.device.kind)}{o.device.auto ? ` (${kindBy(o.device.kind_by) || 'automatisch'})` : ''}{o.device.role ? `, Rolle in NetBox: ${o.device.role}` : ''}</dd>
				<dt>Zuerst gesehen</dt><dd>{stamp(o.device.first_seen)}</dd>
				<dt>Zuletzt gesehen</dt><dd>{stamp(o.device.last_seen)}</dd>
			</dl>
		</div>
		{#if edit}<EditDevice device={o.device} onclose={() => (edit = false)} />{/if}
	{:else if !l.error}<p class="sub">Lädt …</p>{/if}
</div>
