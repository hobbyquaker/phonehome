<script module lang="ts">
	import { kinds } from './format';
	/** The categories a page leaves out. Remembered per page and browser; one that is new later is shown. */
	export function remembered(place: string) {
		let list = $state<string[]>([]);
		try {
			list = (JSON.parse(localStorage.getItem(place) ?? '[]') as string[]).filter((k) => k in kinds);
		} catch {
			// Unreadable or not allowed: everything is shown.
		}
		return {
			get list() {
				return list;
			},
			set list(l: string[]) {
				list = l;
				try {
					localStorage.setItem(place, JSON.stringify(l));
				} catch {
					// It holds until the page is closed.
				}
			}
		};
	}
</script>

<script lang="ts">
	import { t } from './text';
	import { kindWords } from './format';
	import Icon from './Icon.svelte';
	import Kind from './Kind.svelte';
	import Menu from './Menu.svelte';
	let { counts, hidden, onchange }: { counts: Record<string, number>; hidden: string[]; onchange: (hidden: string[]) => void } = $props();
	const present = $derived(Object.keys(kinds).filter((k) => counts[k]));
	const off = $derived(present.filter((k) => hidden.includes(k)));
	const label = $derived(!off.length ? t.filter.all : off.length === present.length ? t.filter.none : t.filter.some(present.length - off.length, present.length));
	const toggle = (k: string) => onchange(hidden.includes(k) ? hidden.filter((x) => x !== k) : [...hidden, k]);
</script>

<Menu label={t.filter.label(label)} cls={off.length ? 'btn filter on' : 'btn filter'} title={off.length ? t.filter.hidden(off.map(kindWords).join(', ')) : undefined}>
	{#snippet button()}<span>{label}</span><Icon name="down" size={11} />{/snippet}
	{#snippet children()}
		<div class="pick" role="group" aria-label={t.common.categories}>
			<div class="line all"><label><input type="checkbox" checked={!off.length} indeterminate={off.length > 0 && off.length < present.length} onchange={() => onchange(off.length ? [] : present)} /><span>{t.filter.every}</span></label></div>
			{#each present as k (k)}
				<div class="line">
					<label><input type="checkbox" checked={!hidden.includes(k)} onchange={() => toggle(k)} /><Kind kind={k} many={kindWords(k)} bare /></label>
					<span class="n sub">{counts[k]}</span>
					<button class="lnk" aria-label={t.filter.onlyThis(kindWords(k))} onclick={() => onchange(present.filter((x) => x !== k))}>{t.filter.only}</button>
				</div>
			{/each}
		</div>
	{/snippet}
</Menu>
