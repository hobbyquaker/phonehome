<script lang="ts">
	// The category of a device: a word, a colour and an icon, the same everywhere. With onclick it is a button.
	import { t } from './text';
	import { kinds, kindWord } from './format';
	import Icon, { type IconName } from './Icon.svelte';
	let { kind, onclick, bare = false, many }: { kind: string; onclick?: (e: MouseEvent) => void; bare?: boolean; many?: string } = $props();
	const key = $derived(kind in kinds ? kind : 'unknown');
</script>

{#snippet inner()}<Icon name={key as IconName} size={13} /><span>{many ?? kindWord(kind)}</span>{/snippet}
{#if onclick}<button class="kind k-{key}" title={t.facts.change(kindWord(kind))} {onclick}>{@render inner()}</button>
{:else}<span class={['kind', `k-${key}`, bare && 'bare']}>{@render inner()}</span>{/if}
