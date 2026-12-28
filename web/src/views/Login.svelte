<script lang="ts">
	import Icon from '../lib/Icon.svelte';
	import { asError, signIn, signInWay, type ApiError } from '../lib/api';
	import Notice from '../lib/Notice.svelte';
	import { app } from '../lib/store.svelte';
	import { t } from '../lib/text';
	const texts: Record<string, string> = t.login.errors;

	let mode = $state<'' | 'oidc' | 'password'>('');
	let error = $state<ApiError | null>(null);
	let busy = $state(false);
	let user = $state(''),
		password = $state('');
	let field = $state<HTMLInputElement>();
	async function ask() {
		error = null;
		try {
			mode = (await signInWay()).mode;
		} catch (x) {
			error = asError(x);
		}
	}
	ask();
	async function send(e: SubmitEvent) {
		e.preventDefault();
		busy = true;
		error = null;
		try {
			await signIn(user, password);
			location.reload(); // the page begins anew, and the browser sees that the password was right
			return;
		} catch (x) {
			error = asError(x);
		}
		busy = false;
		password = '';
		field?.focus();
	}
</script>

<div class="login">
	<div class="modal">
		<h1><Icon name="logo" size={20} />phonehome</h1>
		<p class="sub">{t.login.what}</p>
		{#if app.loginError}<div class="note bad" role="alert">{texts[app.loginError] ?? t.login.errors.internal}</div>{/if}
		<Notice {error} retry={mode ? undefined : ask} />
		{#if mode === 'oidc'}<a class="btn pri" href="/auth/login">{t.login.signIn}</a>
		{:else if mode === 'password'}
			<!-- Names and autocomplete are what password managers look for. -->
			<form method="post" action="/auth/password" onsubmit={send}>
				<label class="field"><span>{t.login.user}</span><input class="inp" name="username" autocomplete="username" autocapitalize="none" spellcheck="false" required bind:value={user} /></label>
				<label class="field"><span>{t.login.password}</span><input class="inp" type="password" name="password" autocomplete="current-password" required bind:value={password} bind:this={field} /></label>
				<button class="btn pri" disabled={busy}>{t.login.signIn}</button>
			</form>
		{:else if !error}<p class="sub">{t.common.loading}</p>{/if}
	</div>
</div>
