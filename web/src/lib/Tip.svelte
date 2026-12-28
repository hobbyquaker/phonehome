<script module lang="ts">
	const tip = $state({ lines: [] as string[], x: 0, y: 0 });
	let owner: Element | null = null;
	/** Shows lines beside the pointer; the first one is the heading. */
	export function tooltip(lines: () => string[]) {
		return (node: Element) => {
			const show = (e: Event) => {
				owner = node;
				tip.lines = lines();
				const box = node.getBoundingClientRect();
				const at = e instanceof PointerEvent ? { x: e.clientX, y: e.clientY } : { x: box.x + box.width / 2, y: box.y };
				tip.x = Math.max(8, Math.min(at.x + 14, innerWidth - 270));
				tip.y = Math.min(at.y + 16, innerHeight - 30 - 18 * tip.lines.length);
			};
			// A click can take the element away under the pointer: the browser then says "leave" in the middle of drawing, and state may only change after that.
			const hide = () => queueMicrotask(() => owner === node && (tip.lines = []));
			for (const e of ['pointermove', 'pointerdown', 'focus']) node.addEventListener(e, show);
			for (const e of ['pointerleave', 'blur']) node.addEventListener(e, hide);
			return hide;
		};
	}
</script>

{#if tip.lines.length}
	<div class="tip" role="tooltip" style:left="{tip.x}px" style:top="{tip.y}px">
		{#each tip.lines as l, i (i)}{#if i === 0}<b>{l}</b>{:else}<span>{l}</span>{/if}{/each}
	</div>
{/if}
