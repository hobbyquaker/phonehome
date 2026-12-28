<script lang="ts">
	import { t } from '../lib/text';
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
			...(named.length > list.length ? [{ key: -1, name: t.device.otherServices, color: 'var(--s5)', values: others[dir] }] : []),
			...(o.dests.some(grey) ? [{ key: -2, name: o.device.level === 'services' ? t.device.onlyOperator : t.device.notDetailed, color: 'var(--rest)', values: unknown[dir] }] : [])
		];
		return { up: build('up'), down: build('down') };
	});
	const rows = $derived((o?.dests ?? []).filter((d) => d.kind !== 'total'));
	const toggle = (id: number) => choose('open', open === id ? '' : String(id));
</script>

<div class="bar">
	<a class="ibtn" href={link('devices')} aria-label={t.device.back} title={t.device.back}><Icon name="back" /></a>
	<h1 title={o?.device.name}>{o?.device.name ?? '…'}</h1>
	{#if o}<Kind kind={o.device.kind} /><span class="chip hide">{o.device.net}</span>{/if}
	<button class="btn" disabled={!o} onclick={() => (edit = true)}><Icon name="pencil" size={12} />{t.common.sort}</button>
	<div class="sp"></div>
	<Seg label={t.common.range} value={range()} options={ranges} onpick={(v) => choose('range', v)} />
</div>
<div class={['page', l.old && 'old']}>
	<Notice error={l.error} retry={l.error?.status === 404 ? undefined : l.again} />
	{#if o && chart}
		{#if o.device.level !== 'services'}
			<div class="note info">
				<div>{o.device.kind === 'unknown' ? t.device.unsorted : t.device.onlyTotals}</div>
				<button class="btn" onclick={() => (edit = true)}>{t.common.sort}</button>
			</div>
		{/if}
		<div class="card">
			<div class="hd"><h2>{t.device.sentPer[range()]}</h2><span class="sub">{bytes(o.device.up)} {inRange(o.range)}</span></div>
			<div class="lg">{#each chart.up as s (s.key)}<span><i style:background={s.color}></i>{s.name}</span>{/each}{#if o.covered.some((c) => c < 0.5)}<span><i class="gap"></i>{t.common.notCounted}</span>{/if}</div>
			<Bars starts={o.starts} covered={o.covered} stacks={chart.up} range={o.range} label={t.device.sentPer[range()]} />
		</div>
		<div class="card">
			<div class="hd"><h2>{t.device.receivedPer[range()]}</h2><span class="sub">{bytes(o.device.down)} {t.device.ownScale(inRange(o.range))}</span></div>
			<Bars starts={o.starts} covered={o.covered} stacks={chart.down} range={o.range} height={170} label={t.device.receivedPer[range()]} />
		</div>
		{#if o.device.level === 'services'}
			<div class="card">
				<div class="hd"><h2>{t.device.where}</h2><span class="sub">{t.device.whereHint(inRange(o.range))}</span></div>
				{#if rows.length}
					<table class="fix where">
						<thead><tr><th>{t.device.service}</th><th class="n">{t.common.sent}</th><th class="n">{t.common.received}</th><th class="hide">{t.device.recognisedBy}</th><th class="hide">{t.device.country}</th><th class="n hide">{t.device.firstSeen}</th></tr></thead>
						<tbody>
							{#each rows as d (d.id)}
								<tr class="go" onclick={() => toggle(d.id)}>
									<td title={destName(d)}><button class={['fold', open === d.id && 'on']} aria-expanded={open === d.id} onclick={(e) => (e.stopPropagation(), toggle(d.id))}><Icon name="right" size={12} /><span>{destName(d)}</span></button></td>
									<td class="n">{bytes(d.up)}</td><td class="n">{bytes(d.down)}</td>
									<td class="hide sub" title={d.operators.length ? t.device.netOf(d.operators.join(', ')) : ''}>{byWord(d.by)}</td>
									<td class="hide sub" title={d.countries.map(country).join(', ')}>{d.countries.length ? d.countries.map(country).join(', ') : '–'}</td>
									<td class="n hide sub">{d.first_seen.startsWith('0001') ? '–' : when(d.first_seen)}</td>
								</tr>
								{#if open === d.id}<tr class="inner"><td colspan={phone.on ? 3 : 6}><HostList dest={d.id} device={o.device.id} /><a class="lnk" href={link('dest', d.id)}>{t.device.whoElse(d.name)}</a></td></tr>{/if}
							{/each}
						</tbody>
					</table>
				{:else}<p class="sub">{t.common.nothing}</p>{/if}
			</div>
			{#if o.unnamed.length}
				<div class="card">
					<div class="hd"><h2>{t.device.unknownNets}</h2><span class="sub">{t.device.unknownNetsHint}</span></div>
					<table class="fix where">
						<thead><tr><th>{t.common.net}</th><th class="n">{t.common.sent}</th><th class="n">{t.common.received}</th><th class="hide">{t.device.traffic}</th><th class="hide">{t.common.name}</th><th class="n hide">{t.common.last}</th></tr></thead>
						<tbody>{#each o.unnamed as u (u.net + u.class)}<tr><td class="mono">{u.net}</td><td class="n">{bytes(u.up)}</td><td class="n">{bytes(u.down)}</td><td class="hide sub">{className(u.class)}</td><td class="hide mono" title={u.host}>{u.host || '–'}</td><td class="n hide sub">{when(u.last_seen)}</td></tr>{/each}</tbody>
					</table>
				</div>
			{/if}
		{/if}
		<div class="card">
			<div class="hd"><h2>{t.common.device}</h2></div>
			<dl>
				<dt>{t.common.mac}</dt><dd class="mono">{o.device.mac}{#if o.device.random}<span class="chip">{t.device.random}</span>{/if}</dd>
				{#if o.device.vendor}<dt>{t.device.vendor}</dt><dd>{o.device.vendor}</dd>{/if}
				{#if o.device.model}<dt>{t.facts.model}</dt><dd>{o.device.model}</dd>{/if}
				<dt>{t.device.address}</dt><dd class="mono">{o.device.ip || '–'}</dd>
				{#if o.device.dns}<dt>{t.common.dns}</dt><dd class="mono">{o.device.dns}</dd>{/if}
				<dt>{t.common.net}</dt><dd>{o.device.net}</dd>
				{#if o.device.hardware}<dt>{t.common.type}</dt><dd>{o.device.hardware}</dd>{/if}
				{#if o.device.location}<dt>{t.common.place}</dt><dd>{o.device.location}</dd>{/if}
				<dt>{t.device.nameFrom}</dt><dd>{t.device.from[o.device.name_from]}{#if o.device.link}, <a class="lnk" href={o.device.link} target="_blank" rel="noreferrer">{t.device.seeNetbox}</a>{/if}</dd>
				<dt>{t.common.category}</dt><dd>{kindWord(o.device.kind)}{o.device.auto ? ` (${kindBy(o.device.kind_by) || t.device.automatic})` : ''}{o.device.role ? t.device.role(o.device.role) : ''}</dd>
				<dt>{t.device.firstSeen}</dt><dd>{stamp(o.device.first_seen)}</dd>
				<dt>{t.device.lastSeen}</dt><dd>{stamp(o.device.last_seen)}</dd>
			</dl>
		</div>
		{#if edit}<EditDevice device={o.device} onclose={() => (edit = false)} />{/if}
	{:else if !l.error}<p class="sub">{t.common.loading}</p>{/if}
</div>
