<script lang="ts">
	// The keys for dashboards: make one, see it once, delete it.
	import { asError, del, post, type Access, type ApiError } from './api';
	import { ago, stamp, when } from './format';
	import Modal from './Modal.svelte';
	import Notice from './Notice.svelte';
	import { t } from './text';
	let { list, again }: { list: Access[]; again: () => Promise<void> } = $props();

	let adding = $state(false);
	let name = $state(''),
		scope = $state<'dests' | 'devices'>('dests');
	let made = $state<{ name: string; token: string } | null>(null);
	let gone = $state<Access | null>(null);
	let busy = false;
	let error = $state<ApiError | null>(null);
	let copied = $state<'' | 'token' | 'example'>('');
	let byHand = $state(false);
	const example = $derived(made ? `curl -H "Authorization: Bearer ${made.token}" ${location.origin}/read/v1/destinations` : '');

	function add() {
		[name, scope, error, adding] = ['', 'dests', null, true];
	}
	async function create(e: SubmitEvent) {
		e.preventDefault();
		if (busy) return; // the button is not disabled meanwhile: it would lose the focus, and the dialog its keys
		busy = true;
		error = null;
		try {
			const r = await post<{ token: string }>('read-tokens', { name, scope });
			[made, copied, byHand, adding] = [{ name: name.trim(), token: r.token }, '', false, false];
			await again();
		} catch (x) {
			error = asError(x);
		}
		busy = false;
	}
	async function remove() {
		if (busy) return;
		busy = true;
		error = null;
		try {
			await del(`read-tokens/${gone!.id}`);
			gone = null;
		} catch (x) {
			error = asError(x);
		}
		await again();
		busy = false;
	}
	async function copy(e: MouseEvent & { currentTarget: HTMLButtonElement }, what: 'token' | 'example') {
		const field = e.currentTarget.parentElement!.querySelector('textarea')!;
		field.select();
		try {
			await navigator.clipboard.writeText(field.value);
			copied = what;
			byHand = false;
		} catch {
			byHand = true;
		}
	}
	const used = (x: Access) => (x.used ? t.access.used(ago(x.used)) : x.fixed ? t.access.unusedStart : t.access.unused);
</script>

{#snippet secret(what: 'token' | 'example', value: string, rows: number, label: string, button: string)}
	<div class="secret"><textarea class="inp" readonly {rows} aria-label={label} spellcheck="false" {value}></textarea><button type="button" class="btn same" data-first={what === 'token' || undefined} aria-label={button} onclick={(e) => copy(e, what)}>{copied === what ? t.access.copied : t.access.copy}</button></div>
{/snippet}

<div class="card" data-testid="access">
	<div class="hd"><h2>{t.access.title}</h2><span class="sub">{t.access.hint}</span></div>
	{#if list.length}
		<ul class="keys">
			{#each list as x (x.id)}
				<li>
					<b class={{ mono: x.fixed }}>{x.name}</b>
					<span class="sub" title={x.created ? stamp(x.created) : undefined}>{[t.access.scopes[x.scope], x.fixed ? t.access.fixed : t.access.created(when(x.created!)), used(x)].join(' · ')}</span>
					{#if !x.fixed}<button class="btn" aria-label={t.access.removeOne(x.name)} onclick={() => ([gone, error] = [x, null])}>{t.access.remove}</button>{/if}
				</li>
			{/each}
		</ul>
	{:else}<p class="sub">{t.access.empty}</p>{/if}
	<div class="acts"><button class="btn" onclick={add}>{t.access.add}</button></div>
</div>
{#if adding}
	<Modal title={t.access.addTitle} onclose={() => (adding = false)}>
		<form onsubmit={create}>
			<div class="body">
				<label class="field"><span>{t.common.name}</span><input class="inp" data-first required maxlength="60" autocomplete="off" bind:value={name} />{#if error?.fields.name}<small class="badc" role="alert">{error.fields.name}</small>{/if}<small>{t.access.nameHint}</small></label>
				<fieldset>
					<legend>{t.access.scope}</legend>
					<label class="check"><input type="radio" name="scope" value="dests" bind:group={scope} /><span><b>{t.access.scopes.dests}</b><small>{t.access.destsHint}</small></span></label>
					<label class="check"><input type="radio" name="scope" value="devices" bind:group={scope} /><span><b>{t.access.scopes.devices}</b><small>{t.access.devicesHint}</small></span></label>
				</fieldset>
				{#if error && !error.fields.name}<Notice {error} />{/if}
			</div>
			<div class="foot"><button type="button" class="btn" onclick={() => (adding = false)}>{t.common.cancel}</button><button class="btn pri">{t.access.create}</button></div>
		</form>
	</Modal>
{:else if made}
	{const m = $derived(made)}
	<!-- Escape would lose the token for good, so it only closes after copying. -->
	<Modal title={t.access.doneTitle(m.name)} onclose={() => copied && (made = null)}>
		<div class="body">
			<p>{t.access.once}</p>
			{@render secret('token', m.token, 2, t.netbox.token, t.access.copyToken)}
			<p>{t.access.example}</p>
			{@render secret('example', example, 4, t.access.example, t.access.copyExample)}
			<div class="outcome" role="status">{#if byHand}<div class="note"><div>{t.access.copyYourself}</div></div>{/if}</div>
		</div>
		<div class="foot"><button class="btn pri" onclick={() => (made = null)}>{t.common.done}</button></div>
	</Modal>
{:else if gone}
	{const x = $derived(gone)}
	<Modal title={t.access.removeTitle} onclose={() => (gone = null)}>
		<div class="body"><p>{t.access.removeWhat(x.name)}</p><Notice {error} /></div>
		<div class="foot"><button class="btn" onclick={() => (gone = null)}>{t.common.cancel}</button><button class="btn danger" onclick={remove}>{t.access.removeDo}</button></div>
	</Modal>
{/if}
