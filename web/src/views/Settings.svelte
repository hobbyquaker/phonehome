<script lang="ts">
	import Kind from '../lib/Kind.svelte';
	import { asError, post, put, type ApiError, type Level, type RuleSet, type Settings } from '../lib/api';
	import { ago, bytes, kindWords, levelWord, plural, stamp, when } from '../lib/format';
	import Modal from '../lib/Modal.svelte';
	import Notice from '../lib/Notice.svelte';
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
	const rules: Record<string, [string, string]> = {
		new_device: ['Ein neues Gerät ist im Netz', 'Selbst vergebene MAC-Adressen von Smartphones zählen nicht.'],
		upload: ['Ein Gerät sendet weit mehr als sonst', 'Verglichen wird mit der stärksten Stunde der letzten vier Wochen.'],
		foreign_dns: ['Ein Gerät umgeht unser DNS', 'Es fragt fremde DNS-Server, offen oder verschlüsselt.'],
		new_dest: ['Ein Gerät spricht mit einem neuen Ziel', 'Neuer Dienst, neuer Betreiber oder neues Land. Kommt am häufigsten vor.']
	};
	async function save(body: { levels?: Record<string, Level>; rules?: RuleSet }) {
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
			sent[name] = 'angenommen';
		} catch (x) {
			const e = asError(x);
			sent[name] = [e.message, e.detail].filter(Boolean).join(' ');
		}
		sending = '';
	}
	const channel = (n: string) => ({ mail: 'E-Mail', pushover: 'Pushover' })[n] ?? n;
</script>

<div class="bar"><h1>Einstellungen</h1></div>
<div class="page narrow">
	<Notice error={failed ?? l.error} retry={failed ? undefined : l.again} />
	{#if o}
		<div class="card">
			<div class="hd"><h2>Was gespeichert wird</h2><span class="sub">je Kategorie; die Kategorie änderst du beim Gerät. Vorgabe: Dienste bei Dingen, nur Summen bei Computern, Smartphones und Servern.</span></div>
			<table class="fix levels">
				<thead><tr><th>Kategorie</th><th class="n hide">Geräte</th><th>Gespeichert</th></tr></thead>
				<tbody>
					{#each o.kinds as k (k.kind)}
						<tr><td><Kind kind={k.kind} many={kindWords(k.kind)} bare /></td><td class="n hide">{k.kind === 'guest' && k.level === 'off' ? '–' : k.devices}</td>
							<td><select class="inp" aria-label="{kindWords(k.kind)}: gespeichert" value={k.level} onchange={(e) => pick(e, k.kind, k.level)}>
								{#each ['services', 'totals', 'off'] as Level[] as v (v)}<option value={v}>{levelWord(v)}</option>{/each}
							</select></td></tr>
					{/each}
				</tbody>
			</table>
			<p class="sub"><b>Dienste</b>: Summen je Dienst oder Betreiber, dazu {o.host_days} Tage lang die Namen der Gegenstellen. <b>Nur Summen</b>: wie viel, aber nicht wohin. <b>Nicht erfassen</b>: gar nichts, das Gerät erscheint nirgends. Der Zähler auf dem Router hält sich schon selbst daran: Einzelheiten anderer Geräte verlassen ihn nicht.</p>
		</div>
		<div class="card">
			<div class="hd"><h2>Auffälliges</h2><span class="sub">Alles steht auf der Seite. Hier geht es darum, was zusätzlich eine Nachricht auslöst.</span></div>
			{#each o.rule_order as r (r)}
				<label class="check"><input type="checkbox" checked={o.rules.notify[r]} onchange={(e) => rule({ notify: { ...o.rules.notify, [r]: e.currentTarget.checked } })} /><span><b>{rules[r]?.[0] ?? r}</b><small>{rules[r]?.[1]}</small></span></label>
			{/each}
			<div class="limits">
				<label class="field"><span>„Weit mehr“ heißt mindestens das</span><span class="unit"><input class="inp" type="number" min="2" max="1000" value={o.rules.upload_factor} onchange={(e) => rule({ upload_factor: Number(e.currentTarget.value) })} /> ‑fache</span></label>
				<label class="field"><span>und mindestens in einer Stunde</span><span class="unit"><input class="inp" type="number" min="1" max="1000000" value={o.rules.upload_min_mb} onchange={(e) => rule({ upload_min_mb: Number(e.currentTarget.value) })} /> MB</span></label>
			</div>
			<p class="sub">Höchstens eine Nachricht je Gerät und Tag, höchstens fünf am Tag insgesamt.</p>
		</div>
		<div class="card">
			<div class="hd"><h2>Nachrichten</h2></div>
			{#each o.channels as c (c.name)}
				<div class="channel"><b>{channel(c.name)}</b><span class="sub cut" title={c.to}>{c.to}</span><button class="btn" disabled={sending === c.name} onclick={() => test(c.name)}>Testnachricht senden</button><span class="sub answer" role="status">{sending === c.name ? 'sendet …' : (sent[c.name] ?? '')}</span></div>
			{:else}<p class="sub">Es ist kein Weg eingerichtet, also wird nichts verschickt. Pushover und E-Mail werden in der Konfigurationsdatei des Servers eingetragen (<span class="mono">PH_PUSHOVER_…</span>, <span class="mono">PH_SMTP_…</span>).</p>{/each}
			{#if o.messages.length}
				<table class="fix"><thead><tr><th>Nachricht</th><th>Weg</th><th>Ergebnis</th></tr></thead><tbody>
					{#each o.messages as m (m.id)}<tr><td title={m.title}>{when(m.created_at)} {m.title}</td><td class="sub">{channel(m.channel)}</td><td class={{ badc: m.state === 'failed' }} title={m.error}>{{ sent: 'angenommen', waiting: 'wartet', failed: 'nicht angekommen' }[m.state]}</td></tr>{/each}
				</tbody></table>
			{/if}
		</div>
		<div class="card">
			<div class="hd"><h2>Zustand</h2></div>
			<dl>
				<dt>Zähler auf dem Router</dt><dd class={{ warnc: f && f.state !== 'ok' }}>{f ? feederText(f) : '–'}</dd>
				{#if f?.at}
					<dt>Letzte Runde</dt><dd>{plural(f.status.entries, 'Verbindung', 'Verbindungen')} in {f.status.round_ms} ms{f.status.uncounted ? `, ${f.status.uncounted} davon ohne Zähler` : ''}; Arbeitsspeicher {bytes(f.status.mem_kb * 1024)}</dd>
					<dt>Kurze Verbindungen</dt><dd>{f.status.events ? 'werden mitgezählt' : 'gehen verloren, die Meldungen über ihr Ende sind abgeschaltet'}</dd>
					<dt>Namen aus DNS-Antworten</dt><dd>{f.status.names ? 'werden gelesen, nur für Geräte, bei denen Dienste gespeichert werden' : 'werden nicht gelesen'}</dd>
				{/if}
				<dt>Namen der Betreiber</dt><dd class={{ warnc: !o.operators.networks || !!o.operators.error }} title={o.operators.error}>{o.operators.networks ? `${o.operators.networks.toLocaleString('de-DE')} Netze, Stand ${stamp(o.operators.at!)}` : 'Die Liste fehlt, daher sind die meisten Ziele unbekannt. Auf dem Server: phonehome update-operators'}{o.operators.networks && o.operators.error ? '; die neue Liste war nicht brauchbar' : ''}</dd>
				<dt>NetBox</dt><dd class={{ warnc: !!o.netbox?.error }} title={o.netbox?.error}>{!o.netbox ? 'nicht eingerichtet' : o.netbox.error ? `antwortet nicht, Daten von ${ago(o.netbox.at)}` : `${plural(o.netbox.entries, 'Eintrag', 'Einträge')}, gelesen ${ago(o.netbox.at)}`}</dd>
				<dt>Datenbank</dt><dd>{bytes(o.size)} von höchstens {bytes(o.max_size)}</dd>
				<dt>Version</dt><dd>{app.state?.version}{f?.status.version ? `, Zähler ${f.status.version}` : ''}</dd>
			</dl>
		</div>
		<div class="card">
			<div class="hd"><h2>Woher die Namen kommen</h2></div>
			<p class="sub">Betreiber der Netze: iptoasn.com, gemeinfrei (PDDL 1.0). Regeln für Dienste: eigene, dazu eine Auswahl aus v2fly/domain-list-community (MIT-Lizenz). Nichts über deine Geräte wird dafür nach außen gefragt.</p>
		</div>
	{:else if !l.error}<p class="sub">Lädt …</p>{/if}
</div>
{#if down}
	{const d = $derived(down)}
	<Modal title="Weniger speichern?" onclose={() => (down = null)}>
		<div class="body"><p>{kindWords(d.kind)}: künftig <b>{levelWord(d.level)}</b>.</p><p>{d.level === 'off' ? 'Alles, was über diese Geräte schon gespeichert ist, wird endgültig gelöscht.' : 'Die schon gespeicherten Ziele und Namen dieser Geräte werden endgültig gelöscht, die Summen bleiben.'}</p></div>
		<div class="foot"><button class="btn" onclick={() => (down = null)}>Abbrechen</button><button class="btn danger" onclick={() => save({ levels: { [d.kind]: d.level } })}>Ändern und löschen</button></div>
	</Modal>
{/if}
