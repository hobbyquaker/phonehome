<script lang="ts">
	// Who sends how much to whom: the width of a band is the amount. The tables below say the same in numbers.
	import { bytes } from './format';
	import { tooltip } from './Tip.svelte';
	import { go } from './nav';

	export interface Node {
		key: string;
		name: string;
		href?: string;
		grey?: boolean;
		/** What a click does, where the name alone doesn't say it. */
		hint?: string;
	}
	let { left, right, bands, label }: { left: Node[]; right: Node[]; bands: { a: string; b: string; v: number; href?: string }[]; label: string } = $props();
	let width = $state(1000);
	const gap = 27;
	// Room for ten on a side; whoever unfolds more gets a higher picture, not a narrower one.
	const H = $derived(Math.max(440, Math.max(left.length, right.length) * (gap + 7) + 100));
	const labels = $derived(Math.min(250, width * 0.26));
	const x1 = $derived(labels),
		x2 = $derived(width - labels - 10);
	const cut = $derived(Math.floor(labels / 7.2));
	const short = (s: string) => (s.length > cut ? s.slice(0, cut - 1).trimEnd() + '…' : s);

	const drawn = $derived.by(() => {
		const total = bands.reduce((s, b) => s + b.v, 0) || 1;
		const most = Math.max(left.length, right.length);
		const scale = (H - gap * (most - 1) - 3 * most - 24) / total;
		const place = (nodes: Node[], side: 'a' | 'b') => {
			const list = nodes.map((n) => {
				const v = bands.filter((b) => b[side] === n.key).reduce((s, b) => s + b.v, 0);
				return { ...n, v, h: Math.max(3, v * scale), y: 0, used: 0 };
			});
			// Side by side in the middle; in a higher picture both begin at the top, or the few on one side would be out of sight.
			let y = H > 440 ? 14 : (H - list.reduce((s, n) => s + n.h, 0) - gap * (list.length - 1)) / 2;
			for (const n of list) {
				n.y = y;
				y += n.h + gap;
			}
			return list;
		};
		const l = place(left, 'a'),
			r = place(right, 'b');
		const order = (list: Node[], k: string) => list.findIndex((n) => n.key === k);
		const paths = [...bands]
			.sort((p, q) => order(left, p.a) - order(left, q.a) || order(right, p.b) - order(right, q.b))
			.map((b) => {
				const from = l[order(left, b.a)],
					to = r[order(right, b.b)],
					w = b.v * scale;
				const y = from.y + from.used + w / 2,
					z = to.y + to.used + w / 2;
				from.used += w;
				to.used += w;
				return { key: b.a + '|' + b.b, w: Math.max(1.2, w), y, z, grey: from.grey || to.grey, text: `${from.name} → ${to.name}`, v: b.v, href: b.href };
			});
		return { l, r, paths };
	});
</script>

<div class="flow" bind:clientWidth={width}>
	<svg viewBox="0 0 {width} {H}" height={H} role="img" aria-label={label}>
		{#each drawn.paths as p (p.key)}
			<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -- the same links stand in the tables below -->
			<path class={['band', p.grey && 'grey', p.href && 'link']} onclick={() => p.href && go(p.href)} stroke-width={p.w} d="M{x1 + 10} {p.y}C{(x1 + x2) / 2} {p.y} {(x1 + x2) / 2} {p.z} {x2} {p.z}" {@attach tooltip(() => [p.text, bytes(p.v)])} />
		{/each}
		{#each [{ list: drawn.l, x: x1, tx: x1 - 10, end: true }, { list: drawn.r, x: x2, tx: x2 + 20, end: false }] as side (side.end)}
			{#each side.list as n (n.key)}
				<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -- the same links stand in the tables below -->
				<g class={{ node: true, grey: n.grey, link: !!n.href }} onclick={() => n.href && go(n.href)} {@attach tooltip(() => [n.name, bytes(n.v), ...(n.hint ? [n.hint] : [])])}>
					<rect class="hit" x={side.end ? 0 : x2} y={n.y + n.h / 2 - 14} width={labels + 10} height="28" />
					<rect class="beam" x={side.x} y={n.y} width="10" height={n.h} rx="2" />
					<text x={side.tx} y={n.y + n.h / 2 - 1} text-anchor={side.end ? 'end' : 'start'}>{short(n.name)}</text>
					<text class="m" x={side.tx} y={n.y + n.h / 2 + 13} text-anchor={side.end ? 'end' : 'start'}>{bytes(n.v)}</text>
				</g>
			{/each}
		{/each}
	</svg>
</div>
