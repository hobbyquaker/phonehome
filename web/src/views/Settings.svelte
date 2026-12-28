<script lang="ts">
	import { lang, languages, setLang, t, type Lang } from '../lib/text';
	import Access from '../lib/Access.svelte';
	import Kind from '../lib/Kind.svelte';
	import { asError, post, put, type ApiError, type Level, type RuleSet, type Settings } from '../lib/api';
	import { bytes, kindWords, levelWord, number, stamp, when } from '../lib/format';
	import Modal from '../lib/Modal.svelte';
	import Netbox from '../lib/Netbox.svelte';
	import Notice from '../lib/Notice.svelte';
	import Seg from '../lib/Seg.svelte';
	import { feederText } from '../lib/feeder';
	import { app, loader } from '../lib/store.svelte';
	const l = loader<Settings>(() => 'settings');
	const o = $derived(l.data);
	const f = $derived(app.state?.feeder);
	let failed = $state<ApiError | null>(null);
	let down = $state<{ kind: string; level: Level } | null>(null);
	let sending = $state('');
	let sent = $state<Record<string, string>>({});
	const rank = { off: 0, totals: 1, services: 2 };
	const rules: Record<string, string[]> = t.settings.rules;
	async function save(body: { levels?: Record<string, Level>; rules?: RuleSet; language?: Lang }) {
		failed = null;
		try {
			await put('settings', body);
		} catch (x) {
			failed = asError(x);
		}
		down = null;
		await l.again();
	}
	function pick(e: Event & { currentTarget: HTMLSelectElement }, kind: string, now: Level) {
		const level = e.currentTarget.value as Level;
		if (rank[level] < rank[now]) {
			e.currentTarget.value = now;
			down = { kind, level };
		} else save({ levels: { [kind]: level } });
	}
	const rule = (change: Partial<RuleSet>) => save({ rules: { ...$state.snapshot(o!.rules), ...change } });
	async function test(name: string) {
		sending = name;
		try {
			await post('messages/test', { channel: name });
			sent[name] = t.settings.states.sent;
		} catch (x) {
			const e = asError(x);
			sent[name] = [e.message, e.detail].filter(Boolean).join(' ');
		}
		sending = '';
	}
	const channel = (n: string) => ({ mail: t.settings.mail, pushover: 'Pushover' })[n] ?? n;
</script>

<div class="bar"><h1>{t.app.settings}</h1></div>
<div class="page narrow">
	<Notice error={failed ?? l.error} retry={failed ? undefined : l.again} />
	{#if o}
		<div class="card">
			<div class="hd"><h2>{t.settings.kept}</h2><span class="sub">{t.settings.keptHint}</span></div>
			<table class="fix levels">
				<thead><tr><th>{t.common.category}</th><th class="n hide">{t.common.devices}</th><th>{t.common.stored}</th></tr></thead>
				<tbody>
					{#each o.kinds as k (k.kind)}
						<tr><td><Kind kind={k.kind} many={kindWords(k.kind)} bare /></td><td class="n hide">{k.kind === 'guest' && k.level === 'off' ? '–' : k.devices}</td>
							<td><select class="inp" aria-label={t.settings.storedFor(kindWords(k.kind))} value={k.level} onchange={(e) => pick(e, k.kind, k.level)}>
								{#each ['services', 'totals', 'off'] as Level[] as v (v)}<option value={v}>{levelWord(v)}</option>{/each}
							</select></td></tr>
					{/each}
				</tbody>
			</table>
			<p class="sub"><b>{t.settings.services}</b>{t.settings.servicesWhat(o.host_days)}<b>{t.settings.totals}</b>{t.settings.totalsWhat}<b>{t.settings.off}</b>{t.settings.offWhat}</p>
		</div>
		<div class="card">
			<div class="hd"><h2>{t.app.events}</h2><span class="sub">{t.settings.rulesHint}</span></div>
			{#each o.rule_order as r (r)}
				<label class="check"><input type="checkbox" checked={o.rules.notify[r]} onchange={(e) => rule({ notify: { ...o.rules.notify, [r]: e.currentTarget.checked } })} /><span><b>{rules[r]?.[0] ?? r}</b><small>{rules[r]?.[1]}</small></span></label>
			{/each}
			<div class="limits">
				<label class="field"><span>{t.settings.factor}</span><span class="unit"><input class="inp" type="number" min="2" max="1000" value={o.rules.upload_factor} onchange={(e) => rule({ upload_factor: Number(e.currentTarget.value) })} /> {t.settings.times}</span></label>
				<label class="field"><span>{t.settings.least}</span><span class="unit"><input class="inp" type="number" min="1" max="1000000" value={o.rules.upload_min_mb} onchange={(e) => rule({ upload_min_mb: Number(e.currentTarget.value) })} /> MB</span></label>
			</div>
			<p class="sub">{t.settings.few}</p>
		</div>
		<div class="card">
			<div class="hd"><h2>{t.settings.messages}</h2></div>
			{#each o.channels as c (c.name)}
				<div class="channel"><b>{channel(c.name)}</b><span class="sub cut" title={c.to}>{c.to}</span><button class="btn" disabled={sending === c.name} onclick={() => test(c.name)}>{t.settings.test}</button><span class="sub answer" role="status">{sending === c.name ? t.settings.sending : (sent[c.name] ?? '')}</span></div>
			{:else}<p class="sub">{t.settings.noChannel} (<span class="mono">PH_PUSHOVER_…</span>, <span class="mono">PH_SMTP_…</span>).</p>{/each}
			{#if o.messages.length}
				<table class="fix"><thead><tr><th>{t.settings.message}</th><th>{t.settings.channel}</th><th>{t.settings.result}</th></tr></thead><tbody>
					{#each o.messages as m (m.id)}<tr><td title={m.title}>{when(m.created_at)} {m.title}</td><td class="sub">{channel(m.channel)}</td><td class={{ badc: m.state === 'failed' }} title={m.error}>{t.settings.states[m.state]}</td></tr>{/each}
				</tbody></table>
			{/if}
		</div>
		<Netbox netbox={o.netbox} again={l.again} />
		<Access list={o.access} again={l.again} />
		<div class="card">
			<div class="hd"><h2>{t.settings.language}</h2></div>
			<div class="choices">
				<div class="field"><span>{t.settings.languagePage}</span><Seg label={t.settings.languagePage} value={lang} options={languages} onpick={(v) => v !== lang && setLang(v)} /></div>
				<div class="field"><span>{t.settings.languageMessages}</span><Seg label={t.settings.languageMessages} value={o.language} options={languages} onpick={(v) => v !== o.language && save({ language: v })} /></div>
			</div>
		</div>
		<div class="card">
			<div class="hd"><h2>{t.settings.state}</h2></div>
			<dl>
				<dt>{t.settings.counter}</dt><dd class={{ warnc: f && f.state !== 'ok' }}>{f ? feederText(f) : '–'}</dd>
				{#if f?.at}
					<dt>{t.settings.round}</dt><dd>{t.settings.roundWhat(f.status.entries, f.status.round_ms, f.status.uncounted, bytes(f.status.mem_kb * 1024))}</dd>
					<dt>{t.settings.short}</dt><dd>{f.status.events ? t.settings.shortYes : t.settings.shortNo}</dd>
					<dt>{t.settings.dnsNames}</dt><dd>{f.status.names ? t.settings.dnsYes : t.settings.dnsNo}</dd>
				{/if}
				<dt>{t.settings.operators}</dt><dd class={{ warnc: !o.operators.networks || !!o.operators.error }} title={o.operators.error}>{o.operators.networks ? t.settings.operatorsWhat(number(o.operators.networks), stamp(o.operators.at!)) : t.settings.operatorsMissing}{o.operators.networks && o.operators.error ? t.settings.operatorsBad : ''}</dd>
				<dt>{t.settings.database}</dt><dd>{t.settings.databaseWhat(bytes(o.size), bytes(o.max_size))}</dd>
				<dt>{t.settings.version}</dt><dd>{app.state?.version}{f?.status.version ? t.settings.versionCounter(f.status.version) : ''}</dd>
			</dl>
		</div>
		<div class="card">
			<div class="hd"><h2>{t.settings.sources}</h2></div>
			<p class="sub">{t.settings.sourcesWhat}</p>
		</div>
	{:else if !l.error}<p class="sub">{t.common.loading}</p>{/if}
</div>
{#if down}
	{const d = $derived(down)}
	<Modal title={t.settings.lessTitle} onclose={() => (down = null)}>
		<div class="body"><p>{kindWords(d.kind)}{t.settings.lessFrom}<b>{levelWord(d.level)}</b>.</p><p>{d.level === 'off' ? t.settings.lessOff : t.settings.lessTotals}</p></div>
		<div class="foot"><button class="btn" onclick={() => (down = null)}>{t.common.cancel}</button><button class="btn danger" onclick={() => save({ levels: { [d.kind]: d.level } })}>{t.settings.lessDo}</button></div>
	</Modal>
{/if}
