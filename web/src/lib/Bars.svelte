<script lang="ts">
	// Stacked bars over time. Slots in which nothing was counted are shaded: a gap must not look like silence.
	import { t } from './text';
	import type { Range } from './api';
	import { bytes, clock, percent, shortDay } from './format';
	import { tooltip } from './Tip.svelte';

	export interface Stack {
		key: number;
		name: string;
		color: string;
		values: number[];
	}
	let { starts, covered, stacks, range, height = 200, label }: { starts: string[]; covered: number[]; stacks: Stack[]; range: Range; height?: number; label: string } = $props();
	let width = $state(1000);
	const left = 56,
		foot = 22,
		head = 10;

	const sums = $derived(starts.map((_, i) => stacks.reduce((s, x) => s + x.values[i], 0)));
	const axis = $derived.by(() => {
		const top = Math.max(1000, ...sums);
		const unit = 10 ** Math.floor(Math.log10(top / 3));
		const step = [1, 2, 5, 10].map((x) => x * unit).find((x) => top / x <= 4)!;
		return { max: Math.max(top * 1.04, step), ticks: Array.from({ length: Math.floor(top / step) + 1 }, (_, i) => i * step) };
	});
	const slot = $derived((width - left - 4) / starts.length);
	const bar = $derived(Math.max(2, Math.min(24, slot - 2)));
	const base = $derived(height - foot);
	const Y = (v: number) => base - (v / axis.max) * (base - head);
	const name = (i: number) => (range === '24h' ? clock(starts[i]) : range === '1y' ? t.time.weekOf(shortDay(starts[i])) : shortDay(starts[i]));
	const every = $derived(Math.max(1, Math.ceil(46 / slot)));

	/** The segments of one bar from below; 2 px of surface between them, only the top one is rounded. */
	function parts(i: number) {
		let below = 0;
		const list = stacks.filter((s) => s.values[i] > 0).map((s) => {
			const y1 = Y(below),
				y2 = Y((below += s.values[i]));
			return { key: s.key, color: s.color, y: y2, h: y1 - y2 };
		});
		return list
			.map((p, k) => ({ ...p, h: k > 0 && p.h > 3 ? p.h - 2 : p.h, top: k === list.length - 1 }))
			.filter((p) => p.h > 0.3);
	}
	const shape = (x: number, y: number, h: number, top: boolean) => {
		const r = top ? Math.min(4, h, bar / 2) : 0;
		return `M${x} ${y + h}V${y + r}Q${x} ${y} ${x + r} ${y}H${x + bar - r}Q${x + bar} ${y} ${x + bar} ${y + r}V${y + h}Z`;
	};
	const lines = (i: number) =>
		covered[i] < 0.02 && !sums[i]
			? [name(i), t.common.notCounted]
			: [`${name(i)}: ${bytes(sums[i])}`, ...[...stacks].reverse().filter((s) => s.values[i] > 0).map((s) => `${s.name}: ${bytes(s.values[i])}`), ...(covered[i] < 0.9 ? [t.chart.partly(percent(covered[i]))] : [])];
</script>

<div class="chart" bind:clientWidth={width}>
	<svg viewBox="0 0 {width} {height}" {height} role="img" aria-label={label}>
		{#each axis.ticks as v (v)}
			<line x1={left - 6} x2={width} y1={Y(v)} y2={Y(v)} /><text class="m" x={left - 12} y={Y(v) + 4} text-anchor="end">{bytes(v)}</text>
		{/each}
		{#each starts as s, i (s)}
			{const x = $derived(left + i * slot + (slot - bar) / 2)}
			<g class="slot" {@attach tooltip(() => lines(i))}>
				<rect class={['hit', covered[i] < 0.5 && 'gap']} x={left + i * slot} y={head} width={slot} height={base - head} />
				{#each parts(i) as p (p.key)}<path d={shape(x, p.y, p.h, p.top)} fill={p.color} />{/each}
			</g>
			{#if i % every === 0}<text class="m" x={left + i * slot + slot / 2} y={height - 5} text-anchor="middle">{range === '24h' ? clock(s) : shortDay(s)}</text>{/if}
		{/each}
	</svg>
</div>
