<script lang="ts">
	// The host names behind a destination, of one device or of all.
	import type { Hosts } from './api';
	import { bytes, shortDay } from './format';
	import Notice from './Notice.svelte';
	import { loader, range } from './store.svelte';
	let { dest, device = 0 }: { dest: number; device?: number } = $props();
	const l = loader<Hosts>(() => `hosts?dest=${dest}&device=${device}&range=${range()}`);
	const text = (n: string[]) => (n.length === 0 ? 'weitere Namen' : n.length === 1 ? n[0] : `${n.join(' oder ')}`);
</script>

<div class="hostlist" data-testid="hosts">
	<Notice error={l.error} retry={l.again} />
	{#if l.data}
		{#if l.data.hosts.length}
			<table>
				<thead><tr><th>Name, nach dem das Gerät gefragt hat</th><th class="n">Gesendet</th><th class="n">Empfangen</th><th class="n hide">Zuletzt</th></tr></thead>
				<tbody>
					{#each l.data.hosts as h, i (i)}
						<tr><td class={{ mono: h.names.length, sub: !h.names.length }} title={text(h.names)}>{text(h.names)}</td><td class="n">{bytes(h.up)}</td><td class="n">{bytes(h.down)}</td><td class="n hide">{shortDay(h.last)}</td></tr>
					{/each}
					{#if l.data.rest.up + l.data.rest.down > 0}<tr><td class="sub">ohne beobachtete Namensanfrage</td><td class="n">{bytes(l.data.rest.up)}</td><td class="n">{bytes(l.data.rest.down)}</td><td class="hide"></td></tr>{/if}
				</tbody>
			</table>
			<p class="sub">Summen ab dem {shortDay(l.data.from)} Namen werden {l.data.days} Tage aufgehoben, höchstens 100 je Gerät und Tag.</p>
		{:else}<p class="sub">Zu diesem Ziel wurde keine Namensanfrage beobachtet.</p>{/if}
	{:else if !l.error}<p class="sub">Lädt …</p>{/if}
</div>
