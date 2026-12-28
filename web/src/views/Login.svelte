<script lang="ts">
	import Icon from '../lib/Icon.svelte';
	import { app } from '../lib/store.svelte';
	const texts: Record<string, string> = {
		unavailable: 'Der Anmeldedienst antwortet nicht. Bitte später noch einmal versuchen.',
		state: 'Die Anmeldung ist abgelaufen oder wurde in einem anderen Fenster begonnen. Bitte noch einmal anmelden.',
		denied: 'Der Anmeldedienst hat die Anmeldung abgelehnt.',
		failed: 'Die Anmeldung konnte nicht geprüft werden. Der Grund steht im Protokoll des Servers.',
		signing_key: 'Beim Anmeldedienst ist für diese Anwendung kein Signaturschlüssel eingestellt. Ohne ihn lässt sich die Anmeldung nicht prüfen.',
		not_allowed: 'Dieses Konto ist hier nicht freigegeben. Die Liste der erlaubten Konten steht in der Konfiguration des Servers.',
		internal: 'Bei der Anmeldung ist im Server ein Fehler aufgetreten.'
	};
</script>

<div class="login">
	<div class="modal">
		<h1><Icon name="logo" size={20} />phonehome</h1>
		<p class="sub">Welches Gerät sendet wie viel an wen.</p>
		{#if app.loginError}<div class="note bad" role="alert">{texts[app.loginError] ?? texts.internal}</div>{/if}
		<a class="btn pri" href="/auth/login">Anmelden</a>
	</div>
</div>
