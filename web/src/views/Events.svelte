<script lang="ts">
	import { asError, post, type ApiError, type Finding, type Item } from '../lib/api';
	import DeviceFacts from '../lib/DeviceFacts.svelte';
	import EditDevice from '../lib/EditDevice.svelte';
	import { bytes, className, country, plural, shortDay, stamp, when } from '../lib/format';
	import Modal from '../lib/Modal.svelte';
	import Notice from '../lib/Notice.svelte';
	import Seg from '../lib/Seg.svelte';
	import { app, choose, link, loadState, loader, route } from '../lib/store.svelte';
	const l = loader<Finding[]>(() => 'events');
	const show = $derived(route.query.show === 'all' ? 'all' : 'open');
	const open = $derived((l.data ?? []).filter((e) => !e.ok));
	// What was just settled stays where it is, with "Rückgängig".
	let kept = $state<number[]>([]);
	const list = $derived(show === 'all' ? (l.data ?? []) : (l.data ?? []).filter((e) => !e.ok || kept.includes(e.id)));
	let failed = $state<ApiError | null>(null);
	let busy = $state(0);
	let ending = $state(false);
	let edit = $state<Finding | null>(null);

	const unanswered = (e: Finding) => !!e.data.items?.length && e.data.items.every((i) => i.silent);
	const title = (e: Finding) =>
		({
			new_device: `Neues Gerät im Netz „${e.data.net ?? e.device.net}“: ${e.device.name}`,
			upload: `${e.device.name} sendet weit mehr als sonst`,
			foreign_dns: unanswered(e) ? `${e.device.name} fragt einen DNS-Server, der nicht antwortet` : `${e.device.name} umgeht unser DNS`,
			new_dest: e.data.items?.every((i) => i.known) ? `${e.device.name} spricht jetzt mit einem anderen Land` : `${e.device.name} spricht mit ${(e.data.items?.length ?? 1) > 1 ? 'neuen Zielen' : 'einem neuen Ziel'}`
		})[e.rule] ?? e.rule;
	const item = (i: Item) =>
		[`${i.known ? `${i.dest}, jetzt auch in ${country(i.country ?? '')}` : i.dest}: ${bytes(i.up)}`, !i.known && i.country ? country(i.country) : '', i.class && !['web', 'quic'].includes(i.class) ? className(i.class) : '', (i.hosts ?? []).join(' oder ') || (i.net ? `Netz ${i.net}` : ''), i.silent ? 'bekommt keine Antwort' : ''].filter(Boolean).join(', ');
	const mark = (e: Finding) => (e.learning ? 'in der Lernphase' : e.message === 'sent' ? 'Nachricht verschickt' : e.message === 'held' ? 'ohne Nachricht, es waren schon genug' : 'ohne Nachricht');

	async function settle(e: Finding, ok: boolean) {
		busy = e.id;
		failed = null;
		try {
			await post(`events/${e.id}/${ok ? 'ok' : 'open'}`);
			if (ok) kept.push(e.id);
			e.ok = ok;
			await l.again();
			await loadState();
		} catch (x) {
			failed = asError(x);
		}
		busy = 0;
	}
	async function endLearning() {
		try {
			await post('learning/end');
			await loadState();
		} catch (x) {
			failed = asError(x);
		}
		ending = false;
	}
</script>

<div class="bar">
	<h1>Auffälliges</h1>
	<span class="chip">{l.data ? `${open.length} offen` : '…'}</span>
	<div class="sp"></div>
	<Seg label="Zeigen" value={show} options={[['open', 'Offen'], ['all', 'Alle aus 90 Tagen']]} onpick={(v) => choose('show', v)} />
</div>
<div class="page narrow">
	<Notice error={failed ?? l.error} retry={failed ? undefined : l.again} />
	{#if app.state?.learning}
		<div class="note info">
			<div><b>Lernphase{app.state.learning_until ? ` bis ${shortDay(app.state.learning_until)}` : ''}.</b> phonehome merkt sich, womit deine Geräte normalerweise sprechen. Bis dahin gibt es keine Nachrichten.</div>
			<button class="btn" disabled={!app.state.learning_until} onclick={() => (ending = true)}>Jetzt beenden</button>
		</div>
	{/if}
	{#if l.data}
		{#if list.length}
			<div class="card events">
				{#each list as e (e.id)}
					<article class={{ done: e.ok }}>
						<time title={stamp(e.at)}>{when(e.at)}</time>
						<div>
							<h2><a href={link('device', e.device.id)}>{title(e)}</a></h2>
							<DeviceFacts device={e.device} onedit={() => (edit = e)} />
							{#if e.rule === 'new_device'}<!-- everything is in the line above -->
							{:else if e.rule === 'upload'}<p>{bytes(e.data.up)} in einer Stunde, vor allem an {e.data.top}. Üblich sind höchstens {bytes(e.data.usual)} in der Stunde.</p>
							{:else}
								{#each (e.data.items ?? []).slice(0, 5) as i, n (n)}<p>{item(i)}</p>{/each}
								{#if (e.data.items ?? []).length > 5}<p>und {plural(e.data.items!.length - 5, 'weiteres', 'weitere')}</p>{/if}
								{#if e.rule === 'foreign_dns' && unanswered(e)}<p>Das kann eine alte Adresse deines eigenen Routers sein, etwa nach einem neuen IPv6-Präfix, oder ein Server, der gesperrt ist.</p>{/if}
								{#if e.data.before}<p>Bisher nur: {e.data.before}</p>{/if}
							{/if}
							<span class={['chip', e.message === 'sent' && 'chg']}>{mark(e)}</span>
						</div>
						<div class="a">
							{#if e.rule === 'new_device' && e.device.kind === 'unknown'}<button class="btn" onclick={() => (edit = e)}>Einordnen</button>{/if}
							<button class="btn same" disabled={busy === e.id} title={e.ok ? 'Wieder als offen führen' : 'Dafür gibt es keine neue Meldung'} onclick={() => settle(e, !e.ok)}>{e.ok ? 'Rückgängig' : 'Ist in Ordnung'}</button>
						</div>
					</article>
				{/each}
			</div>
		{:else}<div class="empty"><h1>Nichts Auffälliges{show === 'open' ? ' offen' : ''}</h1><p>Hier steht es, wenn ein Gerät weit mehr sendet als sonst, unser DNS umgeht, mit einem neuen Ziel spricht, oder wenn ein neues Gerät auftaucht.</p><a class="btn" href="#/settings">Regeln ansehen</a></div>{/if}
	{:else if !l.error}<p class="sub">Lädt …</p>{/if}
</div>
{#if edit}<EditDevice device={edit.device} onclose={() => (edit = null)} />{/if}
{#if ending}
	<Modal title="Lernphase beenden?" onclose={() => (ending = false)}>
		<div class="body"><p>Alles, was bis jetzt gesehen wurde, gilt dann als normal. Ab sofort wird jedes neue Ziel gemeldet. War die Zeit zu kurz, kommen anfangs mehr Meldungen.</p></div>
		<div class="foot"><button class="btn" onclick={() => (ending = false)}>Abbrechen</button><button class="btn pri" onclick={endLearning}>Lernphase beenden</button></div>
	</Modal>
{/if}
