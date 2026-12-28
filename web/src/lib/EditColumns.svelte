<script lang="ts">
	import { tick } from 'svelte';
	import { flip } from 'svelte/animate';
	import { columns, type Choice } from './columns';
	import Icon from './Icon.svelte';
	import Modal from './Modal.svelte';
	let { choice, own, onchange, onclose }: { choice: Choice; own: boolean; onchange: (c: Choice | null) => void; onclose: () => void } = $props();
	const label = (k: string) => columns.find((c) => c.key === k)!.label;
	const toggle = (k: string) => onchange({ order: choice.order, shown: choice.shown.includes(k) ? choice.shown.filter((x) => x !== k) : [...choice.shown, k] });
	const calm = matchMedia('(prefers-reduced-motion: reduce)').matches;

	let list: HTMLElement;
	// While a row is pulled, its order is only here; it counts when it is let go.
	let pull = $state<{ key: string; order: string[]; y: number; grab: number } | null>(null);
	const order = $derived(pull?.order ?? choice.order);
	const height = () => list.offsetHeight / choice.order.length;

	function start(e: PointerEvent, key: string) {
		if (e.button) return;
		const row = (e.currentTarget as Element).closest('li')!.getBoundingClientRect();
		pull = { key, order: [...choice.order], y: e.clientY, grab: e.clientY - row.top };
		requestAnimationFrame(follow);
	}
	/** Every frame, so that the list also scrolls while the pointer rests at its edge. */
	function follow() {
		if (!pull) return;
		const body = list.parentElement!, view = body.getBoundingClientRect();
		if (pull.y < view.top + 24) body.scrollTop -= 6;
		else if (pull.y > view.bottom - 24) body.scrollTop += 6;
		const from = pull.order.indexOf(pull.key);
		const top = pull.y - pull.grab - list.getBoundingClientRect().top;
		const to = Math.max(0, Math.min(pull.order.length - 1, Math.round(top / height())));
		if (to !== from) pull.order = place(pull.order, from, to);
		offset = Math.max(0, Math.min(list.offsetHeight - height(), top)) - to * height();
		requestAnimationFrame(follow);
	}
	let offset = $state(0);
	function place(all: string[], from: number, to: number) {
		const next = all.toSpliced(from, 1);
		next.splice(to, 0, all[from]);
		return next;
	}
	function drop(keep: boolean) {
		if (!pull) return;
		const next = $state.snapshot(pull.order);
		pull = null;
		offset = 0;
		if (keep && next.join() !== choice.order.join()) onchange({ order: next, shown: choice.shown });
	}
	async function keys(e: KeyboardEvent, i: number) {
		const grip = e.currentTarget as HTMLElement;
		const to = { ArrowUp: i - 1, ArrowDown: i + 1, Home: 0, End: choice.order.length - 1 }[e.key];
		if (to === undefined) return;
		e.preventDefault();
		if (to < 0 || to >= choice.order.length || to === i) return;
		onchange({ order: place(choice.order, i, to), shown: choice.shown });
		await tick();
		grip.focus(); // the row was moved in the document, which takes the focus away
	}
</script>

<!-- On the window: the row moves in the document while it is pulled, and events on it would get lost. -->
<svelte:window onpointermove={(e) => pull && (pull.y = e.clientY)} onpointerup={() => drop(true)} onpointercancel={() => drop(false)} />

<Modal title="Spalten" {onclose}>
	<div class="body">
		<p class="sub">Am Griff ziehen ändert die Reihenfolge. Der Name steht immer vorn. Die Auswahl gilt für diesen Browser.</p>
		<ul class={['columns', pull && 'pulling']} bind:this={list}>
			{#each order as k, i (k)}
				<li class={{ pulled: pull?.key === k }} style:transform={pull?.key === k ? `translateY(${offset}px)` : undefined} animate:flip={{ duration: calm || pull?.key === k ? 0 : 140 }}>
					<button
						class="grip"
						aria-label="{label(k)} verschieben, Platz {i + 1} von {order.length}"
						title="Ziehen, oder mit den Pfeiltasten verschieben"
						onpointerdown={(e) => start(e, k)}
						onkeydown={(e) => keys(e, i)}><Icon name="grip" /></button
					>
					<label class="check"><input type="checkbox" checked={choice.shown.includes(k)} onchange={() => toggle(k)} /><span>{label(k)}</span></label>
				</li>
			{/each}
		</ul>
	</div>
	<div class="foot"><button class="btn" disabled={!own} title="So viele Spalten, wie Platz haben" onclick={() => onchange(null)}>Automatisch</button><button class="btn pri" onclick={onclose}>Fertig</button></div>
</Modal>
