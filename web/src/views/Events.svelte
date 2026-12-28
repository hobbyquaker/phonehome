<script lang="ts">
	import { t } from '../lib/text';
	import { asError, post, type ApiError, type Finding, type Item } from '../lib/api';
	import DeviceFacts from '../lib/DeviceFacts.svelte';
	import EditDevice from '../lib/EditDevice.svelte';
	import { bytes, className, country, shortDay, stamp, when } from '../lib/format';
	import Modal from '../lib/Modal.svelte';
	import Notice from '../lib/Notice.svelte';
	import Seg from '../lib/Seg.svelte';
	import { app, choose, link, loadState, loader, route } from '../lib/store.svelte';
	const l = loader<Finding[]>(() => 'events');
	const show = $derived(route.query.show === 'all' ? 'all' : 'open');
	const open = $derived((l.data ?? []).filter((e) => !e.ok));
	// What was just settled stays where it is, with "Undo".
	let kept = $state<number[]>([]);
	const list = $derived(show === 'all' ? (l.data ?? []) : (l.data ?? []).filter((e) => !e.ok || kept.includes(e.id)));
	let failed = $state<ApiError | null>(null);
	let busy = $state(0);
	let ending = $state(false);
	let edit = $state<Finding | null>(null);

	const unanswered = (e: Finding) => !!e.data.items?.length && e.data.items.every((i) => i.silent);
	function title(e: Finding): string {
		const device = e.device.name;
		switch (e.rule) {
			case 'new_device':
				return t.events.newDevice(e.data.net ?? e.device.net, device);
			case 'upload':
				return t.events.upload(device);
			case 'foreign_dns':
				return unanswered(e) ? t.events.dnsSilent(device) : t.events.dns(device);
			case 'new_dest':
				return e.data.items?.every((i) => i.known) ? t.events.newCountry(device) : (e.data.items?.length ?? 1) > 1 ? t.events.newDests(device) : t.events.newDest(device);
		}
		return e.rule;
	}
	const item = (i: Item) =>
		[`${i.known ? t.events.nowIn(i.dest, country(i.country ?? '')) : i.dest}: ${bytes(i.up)}`, !i.known && i.country ? country(i.country) : '', i.class && !['web', 'quic'].includes(i.class) ? className(i.class) : '', (i.hosts ?? []).join(t.common.or) || (i.net ? t.events.net(i.net) : ''), i.silent ? t.events.noAnswer : ''].filter(Boolean).join(', ');
	const mark = (e: Finding) => (e.learning ? t.events.learned : e.message === 'sent' ? t.events.sent : e.message === 'held' ? t.events.held : t.events.quiet);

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
	<h1>{t.app.events}</h1>
	<span class="chip">{l.data ? t.app.open(open.length) : '…'}</span>
	<div class="sp"></div>
	<Seg label={t.events.show} value={show} options={[['open', t.events.open], ['all', t.events.all]]} onpick={(v) => choose('show', v)} />
</div>
<div class="page narrow">
	<Notice error={failed ?? l.error} retry={failed ? undefined : l.again} />
	{#if app.state?.learning}
		<div class="note info">
			<div><b>{t.events.learning(app.state.learning_until ? shortDay(app.state.learning_until) : '')}</b> {t.events.learningWhat}</div>
			<button class="btn" disabled={!app.state.learning_until} onclick={() => (ending = true)}>{t.events.endNow}</button>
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
							{:else if e.rule === 'upload'}<p>{t.events.uploadWhat(bytes(e.data.up), e.data.top ?? '', bytes(e.data.usual))}</p>
							{:else}
								{#each (e.data.items ?? []).slice(0, 5) as i, n (n)}<p>{item(i)}</p>{/each}
								{#if (e.data.items ?? []).length > 5}<p>{t.events.more(e.data.items!.length - 5)}</p>{/if}
								{#if e.rule === 'foreign_dns' && unanswered(e)}<p>{t.events.silentWhy}</p>{/if}
								{#if e.data.before}<p>{t.events.before(e.data.before)}</p>{/if}
							{/if}
							<span class={['chip', e.message === 'sent' && 'chg']}>{mark(e)}</span>
						</div>
						<div class="a">
							{#if e.rule === 'new_device' && e.device.kind === 'unknown'}<button class="btn" onclick={() => (edit = e)}>{t.common.sort}</button>{/if}
							<button class="btn same" disabled={busy === e.id} title={e.ok ? t.events.reopen : t.events.okHint} onclick={() => settle(e, !e.ok)}>{e.ok ? t.events.undo : t.events.ok}</button>
						</div>
					</article>
				{/each}
			</div>
		{:else}<div class="empty"><h1>{show === 'open' ? t.events.noneOpen : t.events.none}</h1><p>{t.events.noneWhat}</p><a class="btn" href="#/settings">{t.events.seeRules}</a></div>{/if}
	{:else if !l.error}<p class="sub">{t.common.loading}</p>{/if}
</div>
{#if edit}<EditDevice device={edit.device} onclose={() => (edit = null)} />{/if}
{#if ending}
	<Modal title={t.events.endTitle} onclose={() => (ending = false)}>
		<div class="body"><p>{t.events.endWhat}</p></div>
		<div class="foot"><button class="btn" onclick={() => (ending = false)}>{t.common.cancel}</button><button class="btn pri" onclick={endLearning}>{t.events.end}</button></div>
	</Modal>
{/if}
