<script lang="ts" generics="T extends string">
	let { options, value, label, onpick }: { options: [T, string][]; value: T; label: string; onpick: (v: T) => void } = $props();
</script>

<div class="seg" role="group" aria-label={label}>
	{#each options as [v, text] (v)}<button class={{ on: v === value }} aria-pressed={v === value} onclick={() => onpick(v)}>{text}</button>{/each}
</div>
