<script lang="ts">
	import { t } from '../lib/text';
	import HostList from '../lib/HostList.svelte';
	import Icon from '../lib/Icon.svelte';
	import type { Dest, Device } from '../lib/api';
	import { bytes, destName, inRange, ranges } from '../lib/format';
	import Notice from '../lib/Notice.svelte';
	import Seg from '../lib/Seg.svelte';
	import { choose, link, loader, range, route } from '../lib/store.svelte';
	import { go } from '../lib/nav';
	const l = loader<{ dest: Dest; devices: Device[] }>(() => `dests/${Number(route.arg)}?range=${range()}`);
	const o = $derived(l.data);
</script>

<div class="bar">
	<a class="ibtn" href={link('overview')} aria-label={t.common.toOverview} title={t.common.toOverview}><Icon name="back" /></a>
	<h1 title={o ? destName(o.dest) : ''}>{o ? destName(o.dest) : '…'}</h1>
	{#if o?.dest.resolver}<span class="chip" title={t.dest.resolverHint}>{t.dest.resolver}</span>{/if}
	<div class="sp"></div>
	<Seg label={t.common.range} value={range()} options={ranges} onpick={(v) => choose('range', v)} />
</div>
<div class={['page', l.old && 'old']}>
	<Notice error={l.error} retry={l.error?.status === 404 ? undefined : l.again} />
	{#if o}
		{#if o.dest.kind === 'operator'}<div class="note info"><div>{t.dest.operator}</div></div>{/if}
		<div class="two">
			<div class="card">
				<div class="hd"><h2>{t.dest.which}</h2><span class="sub">{inRange(range())}</span></div>
				{#if o.devices.length}
					<table class="fix">
						<thead><tr><th>{t.common.device}</th><th class="n">{t.common.sent}</th><th class="n">{t.common.received}</th></tr></thead>
						<tbody>{#each o.devices as d (d.id)}<tr class="go" onclick={() => go(link('device', d.id))}><td title={d.name}><a href={link('device', d.id)}>{d.name}</a></td><td class="n">{bytes(d.up)}</td><td class="n">{bytes(d.down)}</td></tr>{/each}</tbody>
					</table>
				{:else}<p class="sub">{t.dest.none}</p>{/if}
			</div>
			<div class="card"><div class="hd"><h2>{t.dest.hosts}</h2></div><HostList dest={o.dest.id} /></div>
		</div>
	{:else if !l.error}<p class="sub">{t.common.loading}</p>{/if}
</div>
