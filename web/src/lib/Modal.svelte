<script lang="ts">
	import type { Snippet } from 'svelte';
	let { title, dot = '', wide = false, onclose, children }: { title: string; dot?: string; wide?: boolean; onclose: () => void; children: Snippet } = $props();
	const id = $props.id();

	function open(node: HTMLElement) {
		const before = document.activeElement as HTMLElement | null;
		const items = () => [...node.querySelectorAll<HTMLElement>('button,input,select,textarea,a[href],summary')].filter((e) => !e.hasAttribute('disabled') && e.offsetParent);
		(node.querySelector<HTMLElement>('[data-first]') ?? items()[0] ?? node).focus();
		const key = (e: KeyboardEvent) => {
			if (e.key === 'Escape') {
				e.stopPropagation();
				onclose();
			}
			if (e.key !== 'Tab') return;
			const all = items();
			const at = all.indexOf(document.activeElement as HTMLElement);
			if (e.shiftKey ? at <= 0 : at === all.length - 1) {
				e.preventDefault();
				all.at(e.shiftKey ? -1 : 0)?.focus();
			}
		};
		node.addEventListener('keydown', key);
		return () => before?.focus();
	}
</script>

<div class="veil on">
	<div class={['modal', wide && 'wide']} role="dialog" aria-modal="true" aria-labelledby={id} tabindex="-1" {@attach open}>
		<h1 {id}>{#if dot}<span class="dot {dot}"></span>{/if}{title}</h1>
		{@render children()}
	</div>
</div>
