<script lang="ts">
	import { t } from '../lib/text';
	import Flow, { type Node } from '../lib/Flow.svelte';
	import type { Overview } from '../lib/api';
	import { bytes, destName, grey, inRange, kinds, kindWord, kindWords, percent, ranges, stamp } from '../lib/format';
	import Icon from '../lib/Icon.svelte';
	import Kind from '../lib/Kind.svelte';
	import KindFilter, { remembered } from '../lib/KindFilter.svelte';
	import Notice from '../lib/Notice.svelte';
	import Seg from '../lib/Seg.svelte';
	import { app, choose, direction, link, loader, phone, range, route } from '../lib/store.svelte';
	import { go } from '../lib/nav';

	// The server leaves them out, so that every number fits the others.
	const hidden = remembered('overview-hidden');
	// One category opened by a click: the same page with its devices one by one, and all numbers for them alone.
	const group = $derived(route.query.group in kinds ? route.query.group : '');
	const unfolded = $derived(!!group && route.query.all === '1');
	const hide = $derived(group ? Object.keys(kinds).filter((k) => k !== group) : hidden.list);
	const l = loader<Overview>(() => `overview?range=${range()}${hide.length ? `&hide=${hide.join(',')}` : ''}`);
	const opened = (k: string, all = false) => `${link('overview')}&group=${k}${all ? '&all=1' : ''}`;
	const o = $derived(l.data);
	const dir = $derived(direction());
	const none = $derived(!group && !!o && Object.keys(o.kinds).length > 0 && Object.keys(o.kinds).every((k) => hidden.list.includes(k)));
	const by = $derived(group || route.query.by === 'device' ? 'device' : 'kind');

	const sum = $derived.by(() => {
		let up = 0,
			down = 0,
			known = 0,
			all = 0;
		for (const f of o?.flows ?? []) {
			up += f.up;
			down += f.down;
			all += f[dir];
			if (o!.dests[f.dest].kind === 'service') known += f[dir];
		}
		return { up, down, known: all ? known / all : null };
	});
	const dests = $derived.by(() => {
		const m: Record<number, { id: number; v: number; other: number }> = {};
		for (const f of o?.flows ?? []) {
			const x = (m[f.dest] ??= { id: f.dest, v: 0, other: 0 });
			x.v += f[dir];
			x.other += f[dir === 'up' ? 'down' : 'up'];
		}
		return Object.values(m).sort((a, b) => b.v - a.v);
	});
	const devices = $derived([...(o?.devices ?? [])].sort((a, b) => b[dir] - a[dir]));
	let all = $state(false);
	const listed = $derived(all ? dests : dests.slice(0, 10));

	const flow = $derived.by(() => {
		if (!o) return null;
		const device = Object.fromEntries(o.devices.map((d) => [d.id, d]));
		const leftKey = (id: number) => (by === 'kind' ? device[id].kind : String(id));
		const total: Record<string, number> = {};
		for (const f of o.flows) total[leftKey(f.device)] = (total[leftKey(f.device)] ?? 0) + f[dir];
		const order = Object.keys(total).filter((k) => total[k] > 0).sort((a, b) => total[b] - total[a]);
		const shown = order.length > 9 && !unfolded ? order.slice(0, 8) : order;
		const left: Node[] = shown.map((k) => {
			if (by === 'device') return { key: k, name: device[+k].name, href: link('device', k) };
			const its = o.devices.filter((d) => d.kind === k);
			return its.length === 1 ? { key: k, name: its[0].name, href: link('device', its[0].id) } : { key: k, name: t.overview.several(its.length, kindWords(k)), href: opened(k), hint: t.overview.eachDevice };
		});
		if (shown.length < order.length) left.push({ key: 'rest', name: t.overview.moreDevices(order.length - shown.length), grey: true, ...(group && { href: opened(group, true), hint: t.overview.clickAll }) });
		const used = dests.filter((d) => d.v > 0);
		const top = used.length > 9 ? used.slice(0, 8) : used;
		const right: Node[] = top.map((d) => ({ key: String(d.id), name: destName(o.dests[d.id]), href: o.dests[d.id].kind === 'total' ? undefined : link('dest', d.id), grey: grey(o.dests[d.id]) }));
		if (top.length < used.length) right.push({ key: 'rest', name: t.overview.moreDests(used.length - top.length), grey: true });
		const m: Record<string, { a: string; b: string; v: number; href?: string }> = {};
		for (const f of o.flows) {
			if (!f[dir]) continue;
			const a = shown.includes(leftKey(f.device)) ? leftKey(f.device) : 'rest';
			const b = top.some((d) => d.id === f.dest) ? String(f.dest) : 'rest';
			(m[a + '|' + b] ??= { a, b, v: 0, href: right.find((n) => n.key === b)?.href }).v += f[dir];
		}
		const bands = Object.values(m);
		// The data always flows from left to right: what is received comes from the destinations.
		return dir === 'up' ? { left, right, bands } : { left: right, right: left, bands: bands.map(({ a, b, ...x }) => ({ a: b, b: a, ...x })) };
	});
	const usual = (u: [number, number] | undefined) => (u ? (bytes(u[0]) === bytes(u[1]) ? t.overview.usualAbout(bytes(u[0])) : t.overview.usual(bytes(u[0]), bytes(u[1]))) : t.overview.usualUnknown);
	const max = $derived(dests[0]?.v || 1);
	const totals = $derived(Object.entries(o?.totals ?? {}).sort((a, b) => b[1][0] - a[1][0]));
</script>

<div class="bar">
	{#if group}
		<a class="ibtn" href={link('overview')} aria-label={t.common.toOverview} title={t.common.toOverview}><Icon name="back" /></a>
		<h1>{kindWords(group)}</h1>
	{:else}<h1>{t.overview.title}</h1>{/if}
	<div class="sp"></div>
	{#if !group}<KindFilter counts={o?.kinds ?? {}} hidden={hidden.list} onchange={(h) => (hidden.list = h)} />{/if}
	<Seg label={t.overview.direction} value={dir} options={[['up', t.common.sent], ['down', t.common.received]]} onpick={(v) => choose('dir', v)} />
	<Seg label={t.common.range} value={range()} options={ranges} onpick={(v) => choose('range', v)} />
</div>
<div class={['page', l.old && 'old']}>
	<Notice error={l.error} retry={l.again} />
	{#if o && app.state?.things === 0}
		<div class="card empty">
			<h1>{t.overview.noThings}</h1>
			<p>{t.overview.noThingsWhy}</p>
			<a class="btn pri" href="#/devices">{t.overview.sortDevices}</a>
		</div>
	{/if}
	{#if none}
		<div class="empty"><h1>{t.overview.noKind}</h1><button class="btn" onclick={() => (hidden.list = [])}>{t.overview.allKinds}</button></div>
	{:else if o}
		<div class="kpi">
			<div class="card"><span class="l">{t.common.sent}</span><b>{bytes(sum.up)}</b><small>{usual(o.usual?.up)}</small></div>
			<div class="card"><span class="l">{t.common.received}</span><b>{bytes(sum.down)}</b><small>{usual(o.usual?.down)}</small></div>
			<div class="card"><span class="l">{t.overview.recognised}</span><b>{sum.known === null ? '–' : percent(sum.known)}</b><small>{t.overview.recognisedOf}</small></div>
			<a class="card" href="#/events"><span class="l">{t.app.events}</span><b>{app.state?.open_events ?? '–'}</b><small>{app.state?.learning ? t.overview.learning : t.overview.notSeen}</small></a>
		</div>
		{#if o.covered < 0.9}<p class="sub gapnote">{t.overview.covered(percent(o.covered))}</p>{/if}
		{#if !phone.on && flow && flow.bands.length}
			<div class="card">
				<div class="hd">
					<h2>{dir === 'up' ? t.common.sent : t.common.received} {inRange(o.range)}: {bytes(sum[dir])}</h2>
					<span class="sub">{t.overview.legend}</span>
					<div class="sp"></div>
					{#if !group}<Seg label={t.overview.showAs} value={by} options={[['kind', t.overview.groups], ['device', t.common.devices]]} onpick={(v) => choose('by', v)} />{/if}
				</div>
				<Flow {...flow} label={dir === 'up' ? t.overview.flowUp : t.overview.flowDown} />
			</div>
		{/if}
		<div class="two">
			<div class="card">
				<div class="hd"><h2>{t.overview.dests}</h2><span class="sub">{dir === 'up' ? t.overview.sentWithin(inRange(o.range)) : t.overview.receivedWithin(inRange(o.range))}</span></div>
				{#if dests.length}
					<table class="fix dests">
						<thead><tr><th>{t.overview.dest}</th><th class="n">{t.common.sent}</th><th class="n">{t.common.received}</th></tr></thead>
						<tbody>
							{#each listed as d (d.id)}
								{const x = $derived(o.dests[d.id])}
								<tr class={{ go: x.kind !== 'total' }} onclick={() => x.kind !== 'total' && go(link('dest', d.id))}>
									<td title={destName(x)}>
										{#if x.kind === 'total'}{destName(x)}{:else}<a href={link('dest', d.id)}>{destName(x)}</a>{/if}
										<i class={['meter', grey(x) && 'grey']} style:width="{Math.max(0.5, (d.v / max) * 100)}%"></i>
									</td>
									<td class="n">{bytes(dir === 'up' ? d.v : d.other)}</td><td class="n">{bytes(dir === 'up' ? d.other : d.v)}</td>
								</tr>
							{/each}
						</tbody>
					</table>
					{#if dests.length > 10}<button class="lnk more" onclick={() => (all = !all)}>{all ? t.overview.topTen : t.overview.allDests(dests.length)}</button>{/if}
				{:else}<p class="sub">{t.overview.noDests}</p>{/if}
			</div>
			<div class="col">
				<div class="card">
					<div class="hd"><h2>{t.overview.detailed}</h2><span class="sub">{t.overview.withDests(inRange(o.range))}</span></div>
					{#if devices.length}
						<table class="fix devs">
							<thead><tr><th>{t.common.device}</th><th class="n">{t.common.sent}</th><th class="n">{t.common.received}</th><th class="n hide" title={t.overview.usualSentHint}>{t.overview.usualSent}</th></tr></thead>
							<tbody>
								{#each devices as d (d.id)}
									<tr class="go" onclick={() => go(link('device', d.id))}><td title="{d.name}, {kindWord(d.kind)}"><a href={link('device', d.id)}>{d.name}</a><span class="hide"><Kind kind={d.kind} bare /></span></td><td class="n">{bytes(d.up)}</td><td class="n">{bytes(d.down)}</td><td class="n hide sub">{bytes(d.usual_up)}</td></tr>
								{/each}
							</tbody>
						</table>
					{:else}<p class="sub">{t.overview.noneSorted}</p>{/if}
				</div>
				{#if !group || totals.length}
				<div class="card">
					<div class="hd"><h2>{t.overview.totals}</h2><span class="sub">{t.overview.totalsHint}</span></div>
					{#if totals.length}
						<table class="fix">
							<thead><tr><th>{t.overview.group}</th><th class="n">{t.common.sent}</th><th class="n">{t.common.received}</th></tr></thead>
							<tbody>{#each totals as [k, v] (k)}<tr><td><Kind kind={k} many={kindWords(k)} bare /></td><td class="n">{bytes(v[0])}</td><td class="n">{bytes(v[1])}</td></tr>{/each}</tbody>
						</table>
					{:else}<p class="sub">{t.common.nothing}</p>{/if}
				</div>
				{/if}
			</div>
		</div>
		<p class="sub">{t.overview.since(stamp(o.from))}</p>
	{:else if !l.error}<p class="sub">{t.common.loading}</p>{/if}
</div>
