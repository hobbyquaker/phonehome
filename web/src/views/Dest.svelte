<script lang="ts">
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
	<a class="ibtn" href={link('overview')} aria-label="Zur Übersicht" title="Zur Übersicht"><Icon name="back" /></a>
	<h1 title={o ? destName(o.dest) : ''}>{o ? destName(o.dest) : '…'}</h1>
	{#if o?.dest.resolver}<span class="chip" title="Ob ein Gerät damit unser DNS umgeht, steht unter „Auffälliges“. Ein Ping an diese Adresse ist noch keine Anfrage.">DNS-Server</span>{/if}
	<div class="sp"></div>
	<Seg label="Zeitraum" value={range()} options={ranges} onpick={(v) => choose('range', v)} />
</div>
<div class={['page', l.old && 'old']}>
	<Notice error={l.error} retry={l.error?.status === 404 ? undefined : l.again} />
	{#if o}
		{#if o.dest.kind === 'operator'}<div class="note info"><div>Bekannt ist nur, wem das Netz gehört. In einer Cloud mieten viele, daher sagt das nicht, wessen Dienst dahinter läuft. Die Namen unten helfen oft weiter.</div></div>{/if}
		<div class="two">
			<div class="card">
				<div class="hd"><h2>Welche Geräte</h2><span class="sub">{inRange(range())}</span></div>
				{#if o.devices.length}
					<table class="fix">
						<thead><tr><th>Gerät</th><th class="n">Gesendet</th><th class="n">Empfangen</th></tr></thead>
						<tbody>{#each o.devices as d (d.id)}<tr class="go" onclick={() => go(link('device', d.id))}><td title={d.name}><a href={link('device', d.id)}>{d.name}</a></td><td class="n">{bytes(d.up)}</td><td class="n">{bytes(d.down)}</td></tr>{/each}</tbody>
					</table>
				{:else}<p class="sub">In diesem Zeitraum keines.</p>{/if}
			</div>
			<div class="card"><div class="hd"><h2>Namen der Gegenstellen</h2></div><HostList dest={o.dest.id} /></div>
		</div>
	{:else if !l.error}<p class="sub">Lädt …</p>{/if}
</div>
