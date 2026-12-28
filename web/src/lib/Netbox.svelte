<script lang="ts">
	// The connection to NetBox: enter, test, switch off; and which role there is which category here.
	import { ApiError, asError, post, put, type Netbox } from './api';
	import { ago, kinds, kindWord } from './format';
	import Modal from './Modal.svelte';
	import Notice from './Notice.svelte';
	import { app } from './store.svelte';
	import { t } from './text';
	let { netbox: n, again }: { netbox: Netbox; again: () => Promise<void> } = $props();

	let show = $state<'' | 'edit' | 'off'>('');
	let url = $state(''),
		token = $state(''),
		ca = $state(''),
		forget = $state(false);
	let busy = $state<'' | 'test' | 'save'>('');
	let works = $state('');
	let error = $state<ApiError | null>(null);
	/** Details of devices would be deleted: what the server says about it, and the same request with a yes. */
	let loses = $state<{ message: string; go: () => Promise<void> } | null>(null);
	const stored = $derived(n.has_token && url.trim().replace(/\/+$/, '') === n.url);

	function open(what: 'edit' | 'off') {
		[url, token, ca, forget, works, error] = [n.url, '', n.ca, !n.on, '', null];
		show = what;
	}
	async function change(send: (confirm: boolean) => Promise<unknown>, confirm = false) {
		busy = 'save';
		error = null;
		works = '';
		try {
			await send(confirm);
			show = '';
			loses = null;
			app.tick++;
		} catch (x) {
			const e = asError(x);
			if (e.code === 'loses') loses = { message: e.message, go: () => change(send, true) };
			else {
				error = e;
				loses = null;
			}
		}
		await again();
		busy = '';
	}
	const connection = () => ({ url, token, ca });
	function save(e: SubmitEvent) {
		e.preventDefault();
		change((confirm) => put('netbox', { ...connection(), confirm }));
	}
	async function test() {
		busy = 'test';
		error = null;
		works = '';
		try {
			const r = await post<{ devices: number; vms: number }>('netbox/test', connection());
			works = t.netbox.works(r.devices, r.vms);
		} catch (x) {
			error = asError(x);
		}
		busy = '';
	}
	const off = () => change((confirm) => post('netbox/off', { forget, confirm }));
	function role(e: Event & { currentTarget: HTMLSelectElement }, name: string, now: string) {
		const kind = e.currentTarget.value;
		e.currentTarget.value = now; // until the server has taken it
		change((confirm) => put('netbox/roles', { roles: { [name]: kind }, confirm }));
	}
</script>

{#snippet wrong(field: string)}{#if error?.fields[field]}<small class="badc" role="alert">{error.fields[field]}</small>{/if}{/snippet}

<div class="card" data-testid="netbox">
	<div class="hd"><h2>NetBox</h2><span class="sub">{t.netbox.hint}</span></div>
	{#if !show}<Notice {error} />{/if}
	{#if n.on}
		<dl>
			<dt>{t.netbox.address}</dt><dd class="mono">{n.url}</dd>
			<dt>{t.netbox.read}</dt><dd>{n.at ? t.netbox.readWhat(n.entries, ago(n.at)) : t.netbox.notYet}</dd>
		</dl>
		{#if n.error}<div class="note bad gap" role="status"><div>{n.error}. {n.at ? t.netbox.stale : ''}</div></div>{/if}
	{:else}<p class="sub">{n.url ? t.netbox.offStored : t.netbox.off}</p>{/if}
	{#if n.fixed}<p class="sub gap">{t.netbox.fixed}</p>
	{:else}
		<div class="acts">
			<button class="btn" onclick={() => open('edit')}>{n.on ? t.netbox.change : n.url ? t.netbox.turnOn : t.netbox.setUp}</button>
			{#if n.on || n.url}<button class="btn" onclick={() => open('off')}>{n.on ? t.netbox.turnOff : t.netbox.forgetButton}</button>{/if}
		</div>
	{/if}
	{#if n.on && (n.at || n.roles.length)}
		<div class="hd sect"><h2>{t.netbox.roles}</h2><span class="sub">{n.fixed_roles ? t.netbox.rolesFixed : t.netbox.rolesHint}</span></div>
		{#if n.roles.length}
			<table class="fix levels">
				<thead><tr><th>{t.netbox.role}</th><th class="n hide">{t.netbox.entries}</th><th>{t.common.category}</th></tr></thead>
				<tbody>
					{#each n.roles as r (r.role)}
						<tr><td title={r.role}>{r.role}</td><td class="n hide">{r.entries}</td>
							<td>{#if n.fixed_roles}{r.kind ? kindWord(r.kind) : t.netbox.noKind}{:else}<select class="inp" aria-label={t.netbox.kindOf(r.role)} value={r.kind} disabled={!!busy} onchange={(e) => role(e, r.role, r.kind)}>
								<option value="">{t.netbox.noKind}</option>
								{#each Object.keys(kinds).filter((k) => k !== 'unknown') as k (k)}<option value={k}>{kindWord(k)}</option>{/each}
							</select>{/if}</td></tr>
					{/each}
				</tbody>
			</table>
		{:else}<p class="sub">{t.netbox.noRoles}</p>{/if}
	{/if}
</div>
{#if loses}
	{const l = $derived(loses)}
	<Modal title={t.settings.lessTitle} onclose={() => (loses = null)}>
		<div class="body"><p>{l.message}</p></div>
		<div class="foot"><button class="btn" onclick={() => (loses = null)}>{t.common.cancel}</button><button class="btn danger" disabled={!!busy} onclick={l.go}>{t.settings.lessDo}</button></div>
	</Modal>
{:else if show === 'edit'}
	<Modal title={t.netbox.title} onclose={() => (show = '')}>
		<form onsubmit={save}>
			<div class="body">
				<label class="field"><span>{t.netbox.address}</span><input class="inp" data-first required type="url" inputmode="url" autocomplete="off" placeholder="https://netbox.example.org" bind:value={url} />{@render wrong('url')}{#if /^http:/i.test(url.trim())}<small class="warnc">{t.netbox.plain}</small>{/if}</label>
				<label class="field"><span>{t.netbox.token}</span><input class="inp" type="password" autocomplete="off" required={!stored} placeholder={stored ? t.netbox.tokenStored : ''} bind:value={token} />{@render wrong('token')}<small>{t.netbox.tokenHint}</small></label>
				<details open={!!ca || !!error?.fields.ca}>
					<summary>{t.netbox.ca}</summary>
					<textarea class="inp" rows="5" aria-label={t.netbox.ca} spellcheck="false" autocomplete="off" placeholder="-----BEGIN CERTIFICATE-----" bind:value={ca}></textarea>{@render wrong('ca')}
					<p class="sub">{t.netbox.caHint}</p>
				</details>
				<div class="outcome" role="status">{#if busy}<span class="sub">{t.netbox.testing}</span>{:else if works}<div class="note info"><div>{works}</div></div>{/if}</div>
				{#if error && !Object.keys(error.fields).length}<Notice {error} />{/if}
			</div>
			<div class="foot wrap"><button type="button" class="btn" disabled={!!busy || !url || (!token && !stored)} onclick={test}>{t.netbox.test}</button><div class="sp"></div><button type="button" class="btn" onclick={() => (show = '')}>{t.common.cancel}</button><button class="btn pri" disabled={!!busy}>{t.common.save}</button></div>
		</form>
	</Modal>
{:else if show === 'off'}
	<Modal title={n.on ? t.netbox.offTitle : t.netbox.forgetTitle} onclose={() => (show = '')}>
		<div class="body">
			<p>{n.on ? t.netbox.offWhat : t.netbox.forgetWhat}</p>
			{#if n.on}<label class="check"><input type="checkbox" bind:checked={forget} /><span>{t.netbox.forget}</span></label>{/if}
			<Notice {error} />
		</div>
		<div class="foot"><button class="btn" onclick={() => (show = '')}>{t.common.cancel}</button><button class="btn pri" disabled={!!busy} onclick={off}>{n.on ? t.netbox.offDo : t.netbox.forgetDo}</button></div>
	</Modal>
{/if}
