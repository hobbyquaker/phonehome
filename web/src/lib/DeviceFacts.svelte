<script lang="ts">
	import type { Device } from './api';
	import Kind from './Kind.svelte';
	// What tells a device apart, in one line: for places that otherwise only show its name.
	let { device: d, onedit }: { device: Device; onedit: () => void } = $props();
	const type = $derived(d.hardware || d.model || d.vendor);
</script>

<div class="facts" data-testid="facts">
	<Kind kind={d.kind} onclick={onedit} />
	{#if d.dns}<span title="DNS-Name">{d.dns}</span>{/if}
	{#if d.ip}<span class="mono" title="IP-Adresse">{d.ip}</span>{/if}
	<span class="mono" title={d.random ? 'MAC-Adresse, selbst vergeben' : 'MAC-Adresse'}>{d.mac}</span>
	{#if type}<span title={d.hardware ? 'Gerätetyp aus NetBox' : d.model ? 'Modell' : 'Hersteller der Netzwerkkarte'}>{type}</span>{/if}
	{#if d.location}<span title="Standort aus NetBox">{d.location}</span>{/if}
	{#if d.role}<span title="Rolle in NetBox">Rolle {d.role}</span>{/if}
	{#if d.link}<a class="lnk" href={d.link} target="_blank" rel="noreferrer">NetBox</a>{/if}
</div>
