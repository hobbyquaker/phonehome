<script lang="ts">
	// The host names behind a destination, of one device or of all.
	import { t } from './text';
	import type { Hosts } from './api';
	import { bytes, shortDay } from './format';
	import Notice from './Notice.svelte';
	import { loader, range } from './store.svelte';
	let { dest, device = 0 }: { dest: number; device?: number } = $props();
	const l = loader<Hosts>(() => `hosts?dest=${dest}&device=${device}&range=${range()}`);
	const text = (n: string[]) => (n.length === 0 ? t.hosts.more : n.length === 1 ? n[0] : n.join(t.common.or));
</script>

<div class="hostlist" data-testid="hosts">
	<Notice error={l.error} retry={l.again} />
	{#if l.data}
		{#if l.data.hosts.length}
			<table>
				<thead><tr><th>{t.hosts.name}</th><th class="n">{t.common.sent}</th><th class="n">{t.common.received}</th><th class="n hide">{t.common.last}</th></tr></thead>
				<tbody>
					{#each l.data.hosts as h, i (i)}
						<tr><td class={{ mono: h.names.length, sub: !h.names.length }} title={text(h.names)}>{text(h.names)}</td><td class="n">{bytes(h.up)}</td><td class="n">{bytes(h.down)}</td><td class="n hide">{shortDay(h.last)}</td></tr>
					{/each}
					{#if l.data.rest.up + l.data.rest.down > 0}<tr><td class="sub">{t.hosts.rest}</td><td class="n">{bytes(l.data.rest.up)}</td><td class="n">{bytes(l.data.rest.down)}</td><td class="hide"></td></tr>{/if}
				</tbody>
			</table>
			<p class="sub">{t.hosts.kept(shortDay(l.data.from), l.data.days)}</p>
		{:else}<p class="sub">{t.hosts.none}</p>{/if}
	{:else if !l.error}<p class="sub">{t.common.loading}</p>{/if}
</div>
