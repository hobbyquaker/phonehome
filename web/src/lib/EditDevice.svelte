<script lang="ts">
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

<Modal title="Gerät einordnen" {onclose}>
	<form onsubmit={save}>
		<div class="body">
			<label class="field"><span>Name</span><input class="inp" data-first maxlength="60" placeholder={device.own_name ? '' : device.name} bind:value={name} /><small>Leer: der Name aus NetBox, vom Gerät selbst oder aus dem DHCP.</small></label>
			<label class="field"
				><span>Kategorie</span>
				<select class="inp" bind:value={kind}>
					<option value="">automatisch{device.auto ? ` (${kindWord(device.kind)})` : ''}</option>
					{#each Object.keys(kinds) as k (k)}<option value={k}>{kindWord(k)}</option>{/each}
				</select><small>Die Kategorie entscheidet, wie genau gespeichert wird. Bei welchen Kategorien Dienste und Namen gespeichert werden, steht in den Einstellungen.</small></label
			>
			{#if loses}<div class="note"><div>Für diese Kategorie gelten andere Regeln: Die bisherigen Ziele und Namen dieses Geräts werden dann endgültig gelöscht oder zu einer Summe zusammengefasst.</div></div>{/if}
			<details class="danger">
				<summary>Gerät vergessen</summary>
				<p>Löscht alles, was über „{device.name}“ gespeichert ist. Sendet es wieder, erscheint es als neues Gerät.</p>
				{#if forget}<button type="button" class="btn danger" disabled={busy} onclick={remove}>Endgültig löschen</button>{:else}<button type="button" class="btn" onclick={() => (forget = true)}>Vergessen …</button>{/if}
			</details>
			<Notice {error} />
		</div>
		<div class="foot"><button type="button" class="btn" onclick={onclose}>Abbrechen</button><button class="btn pri" disabled={busy}>Speichern</button></div>
	</form>
</Modal>
