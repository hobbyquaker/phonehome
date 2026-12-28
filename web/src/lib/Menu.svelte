<script lang="ts">
	// A button with a list below it; closes on Escape and on a click elsewhere.
	import Icon from './Icon.svelte';
	import type { Snippet } from 'svelte';
	let { label, cls = 'btn', title, button, children }: { label: string; cls?: string; title?: string; button?: Snippet; children: Snippet<[() => void]> } = $props();
	let open = $state(false);
	let root: HTMLElement;
	const close = () => (open = false);
</script>

<svelte:window
	onclick={(e) => open && !root.contains(e.target as Node) && !(e.target as Element).closest('.veil') && close()}
	onkeydown={(e) => e.key === 'Escape' && open && (close(), root.querySelector('button')?.focus())}
/>
<div class="rel" bind:this={root}>
	<button class={cls} {title} aria-label={button ? label : undefined} aria-expanded={open} onclick={() => (open = !open)}>
		{#if button}{@render button()}{:else}{label} <Icon name="down" size={11} />{/if}
	</button>
	{#if open}<div class="menu">{@render children(close)}</div>{/if}
</div>
