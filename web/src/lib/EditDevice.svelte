<script lang="ts">
	import { t } from './text';
	import { ApiError, asError, del, put, type Device } from './api';
	import { kinds, kindWord } from './format';
	import Modal from './Modal.svelte';
	import { go } from './nav';
	import Notice from './Notice.svelte';
	import { app } from './store.svelte';
	let { device, onclose }: { device: Device; onclose: () => void } = $props();
	// svelte-ignore state_referenced_locally
	let name = $state(device.own_name);
	// svelte-ignore state_referenced_locally
	let kind = $state(device.auto ? '' : device.kind);
	let error = $state<ApiError | null>(null);
	let busy = $state(false);
	let forget = $state(false);
	const things = ['speaker', 'tv', 'player', 'console', 'appliance', 'camera', 'network', 'thing'];
	const loses = $derived(device.level === 'services' && kind !== '' && !things.includes(kind));

	async function save(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		try {
			await put(`devices/${device.id}`, { name, kind });
			app.tick++;
			onclose();
		} catch (x) {
			error = asError(x);
		}
		busy = false;
	}
	async function remove() {
		busy = true;
		try {
			await del(`devices/${device.id}`);
			onclose();
			go('#/devices');
		} catch (x) {
			error = asError(x);
		}
		busy = false;
	}
</script>

<Modal title={t.edit.title} {onclose}>
	<form onsubmit={save}>
		<div class="body">
			<label class="field"><span>{t.common.name}</span><input class="inp" data-first maxlength="60" placeholder={device.own_name ? '' : device.name} bind:value={name} /><small>{t.edit.nameHint}</small></label>
			<label class="field"
				><span>{t.common.category}</span>
				<select class="inp" bind:value={kind}>
					<option value="">{t.edit.automatic(device.auto ? kindWord(device.kind) : '')}</option>
					{#each Object.keys(kinds) as k (k)}<option value={k}>{kindWord(k)}</option>{/each}
				</select><small>{t.edit.kindHint}</small></label
			>
			{#if loses}<div class="note"><div>{t.edit.loses}</div></div>{/if}
			<details class="danger">
				<summary>{t.edit.forget}</summary>
				<p>{t.edit.forgetWhat(device.name)}</p>
				{#if forget}<button type="button" class="btn danger" disabled={busy} onclick={remove}>{t.edit.forgetSure}</button>{:else}<button type="button" class="btn" onclick={() => (forget = true)}>{t.edit.forgetButton}</button>{/if}
			</details>
			<Notice {error} />
		</div>
		<div class="foot"><button type="button" class="btn" onclick={onclose}>{t.common.cancel}</button><button class="btn pri" disabled={busy}>{t.common.save}</button></div>
	</form>
</Modal>
