<script lang="ts">
	import { t } from './text';
	import type { Device } from './api';
	import Kind from './Kind.svelte';
	// What tells a device apart, in one line: for places that otherwise only show its name.
	let { device: d, onedit }: { device: Device; onedit: () => void } = $props();
	const type = $derived(d.hardware || d.model || d.vendor);
</script>

<div class="facts" data-testid="facts">
	<Kind kind={d.kind} onclick={onedit} />
	{#if d.dns}<span title={t.common.dns}>{d.dns}</span>{/if}
	{#if d.ip}<span class="mono" title={t.common.ip}>{d.ip}</span>{/if}
	<span class="mono" title={d.random ? t.facts.macRandom : t.common.mac}>{d.mac}</span>
	{#if type}<span title={d.hardware ? t.facts.typeNetbox : d.model ? t.facts.model : t.facts.vendor}>{type}</span>{/if}
	{#if d.location}<span title={t.facts.placeNetbox}>{d.location}</span>{/if}
	{#if d.role}<span title={t.facts.roleNetbox}>{t.facts.role(d.role)}</span>{/if}
	{#if d.link}<a class="lnk" href={d.link} target="_blank" rel="noreferrer">NetBox</a>{/if}
</div>
