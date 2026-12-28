import { box, expect, noSideways, report, test } from './base';

const row = (page: import('@playwright/test').Page, table: string, name: string | RegExp) => page.locator(`table.${table} tbody tr`).filter({ hasText: name }).first();

test('overview, a device, its names, back', async ({ page }) => {
	await page.goto('/');
	await expect(page.getByRole('heading', { name: 'Wer sendet wie viel an wen' })).toBeVisible();
	await expect(page.locator('.flow .band').first()).toBeVisible();
	await expect(page.getByText('Zustand ansehen')).toHaveCount(0); // the demo's feeder is alive
	// Devices of people appear as a sum, not by name.
	await expect(page.getByRole('cell', { name: 'Laptops / Computer' })).toBeVisible();
	await expect(page.locator('main')).not.toContainText('laptop');
	await expect(page.locator('main')).not.toContainText('person.example');

	// Which kinds are broken down is a setting, so the table names the kind of each and claims nothing about all.
	await expect(page.getByRole('heading', { name: 'Aufgeschlüsselte Geräte' })).toBeVisible();
	await expect(row(page, 'devs', 'Echo Küche')).toContainText('Lautsprecher');

	const before = await box(page.locator('.flow'));
	await page.getByRole('button', { name: 'Empfangen' }).click();
	await expect(page).toHaveURL(/dir=down/);
	await page.getByRole('button', { name: '30 Tage' }).click();
	await expect(page.locator('.page.old')).toHaveCount(0);
	expect(await box(page.locator('.flow'))).toEqual(before);
	// The data flows from left to right: received data starts at the destinations.
	const node = async (name: string) => (await page.locator('.flow .node').filter({ hasText: name }).boundingBox())!.x;
	expect(await node('Netflix')).toBeLessThan(await node('2 Fernseher'));
	await expect(page.getByRole('img', { name: 'von Zielen zu Geräten' })).toBeVisible();

	await row(page, 'devs', 'Fernseher Wohnzimmer').click();
	await expect(page.getByRole('heading', { name: 'Fernseher Wohnzimmer' })).toBeVisible();
	await expect(page.getByRole('button', { name: '30 Tage' })).toHaveAttribute('aria-pressed', 'true');
	const netflix = row(page, 'where', 'Netflix');
	await netflix.click();
	await expect(page.getByTestId('hosts')).toContainText('nflxvideo.net');
	await page.reload();
	await expect(page.getByTestId('hosts')).toContainText('nflxvideo.net');
	await page.goBack();
	await expect(page.getByRole('heading', { name: 'Wer sendet wie viel an wen' })).toBeVisible();
});

test('a group in the diagram opens: its devices one by one, and who of them it was', async ({ page }) => {
	await page.goto('/#/overview?range=30d');
	const node = (name: string | RegExp) => page.locator('.flow .node').filter({ hasText: name });
	await node('2 Fernseher').hover();
	await expect(page.getByRole('tooltip')).toContainText('einzelnen Geräte');
	const sum = (await node('2 Fernseher').locator('text.m').textContent())!;
	await node('2 Fernseher').click();
	await expect(page).toHaveURL(/range=30d.*group=tv/);
	await expect(page.getByRole('heading', { name: 'Fernseher', exact: true })).toBeVisible();
	await expect(node('Fernseher Wohnzimmer')).toBeVisible();
	await expect(page.locator('.page.old')).toHaveCount(0);
	// All numbers are those of the group alone.
	await expect(page.locator('.flow').locator('xpath=..').getByRole('heading')).toContainText(sum);
	await expect(page.locator('table.devs tbody tr')).toHaveCount(2);
	await expect(page.locator('main')).not.toContainText('Echo Küche');
	await page.getByRole('button', { name: 'Empfangen' }).click();
	await expect(page).toHaveURL(/group=tv.*dir=down/);
	await noSideways(page);
	await page.reload();
	await expect(node('Fernseher Wohnzimmer')).toBeVisible();

	// A band leads to its destination, where the devices behind it stand.
	await page.locator('.flow .band.link').first().click();
	await expect(page.getByRole('heading', { name: 'Welche Geräte' })).toBeVisible();
	await page.goBack();
	await page.getByRole('link', { name: 'Zur Übersicht' }).click();
	await expect(node('2 Fernseher')).toBeVisible();
	await page.goto('/#/overview?group=nonsense');
	await expect(page.getByRole('heading', { name: 'Wer sendet wie viel an wen' })).toBeVisible();
});

test('a large group: the largest first, the others on a click', async ({ page }) => {
	await page.route(/\/api\/overview\?.*hide=/, async (r) => {
		const res = await r.fetch();
		const body = await res.json();
		const d = body.devices[0], f = body.flows.find((x: { device: number; up: number }) => x.device === d.id && x.up);
		body.devices = Array.from({ length: 49 }, (_, i) => ({ ...d, id: 9000 + i, name: `rechner-${i}-mit-einem-ziemlich-langen-namen` }));
		body.flows = body.devices.map((x: { id: number }, i: number) => ({ ...f, device: x.id, up: f.up * (50 - i) }));
		await r.fulfill({ response: res, json: body });
	});
	await page.goto('/#/overview?group=tv');
	const nodes = page.locator('.flow .node').filter({ hasText: 'rechner-' });
	await expect(nodes).toHaveCount(8);
	await page.locator('.flow .node').filter({ hasText: '41 weitere Geräte' }).click();
	await expect(nodes).toHaveCount(49);
	const ys = await Promise.all((await nodes.all()).map(async (n) => (await n.locator('text').first().boundingBox())!.y));
	for (let i = 1; i < ys.length; i++) expect(ys[i] - ys[i - 1]).toBeGreaterThan(24);
	await noSideways(page);
	if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/group-all-${test.info().project.name}.png` });
	await nodes.nth(20).click();
	await expect(page).toHaveURL(/device\/9020/);
});

test('sort the devices: by name, by amount, and it survives a reload', async ({ page }) => {
	await page.goto('/#/devices');
	const names = () => page.locator('table.all tbody td:first-child').allInnerTexts();
	const heads = page.locator('table.all th');
	await expect(heads.nth(3)).toBeVisible();
	const at = async () => Promise.all((await heads.all()).map(box));
	const before = await at();
	const head = (name: string) => page.getByRole('columnheader', { name });
	const de = new Intl.Collator('de', { numeric: true, sensitivity: 'base' }).compare;

	await head('Gerät').getByRole('button').click();
	await expect(head('Gerät')).toHaveAttribute('aria-sort', 'ascending');
	const up = await names();
	expect(up.length).toBeGreaterThan(3);
	expect(up).toEqual([...up].sort(de));
	await head('Gerät').getByRole('button').click();
	await expect(head('Gerät')).toHaveAttribute('aria-sort', 'descending');
	expect(await names()).toEqual([...up].reverse());
	expect(await at()).toEqual(before);
	await page.reload();
	await expect(head('Gerät')).toHaveAttribute('aria-sort', 'descending');
	expect(await names()).toEqual([...up].reverse());

	await head('Gesendet').getByRole('button').click();
	await expect(head('Gesendet')).toHaveAttribute('aria-sort', 'descending');
	await expect(head('Gerät')).not.toHaveAttribute('aria-sort');
	const size = (s: string) => {
		const [n, u] = s.trim().split(/\s/);
		return Number(n.replace('.', '').replace(',', '.')) * 1000 ** ['B', 'kB', 'MB', 'GB', 'TB'].indexOf(u);
	};
	const column = (await heads.allInnerTexts()).findIndex((t) => t.startsWith('Gesendet')) + 1;
	const sent = (await page.locator(`table.all tbody td:nth-child(${column})`).allInnerTexts()).map(size);
	expect(sent).toEqual([...sent].sort((a, b) => b - a));
});

// The demo has neither NetBox nor a DNS: this adds what they would say.
const extra = { dns: 'echo-kueche.lan.example.org', hardware: 'Example Echo 9', location: 'Dachboden', role: 'Media', link: 'https://netbox.example.org/dcim/devices/9/' };
const enrich = async (page: import('@playwright/test').Page) => {
	await page.route(/\/api\/(devices\?|events$)/, async (r) => {
		const res = await r.fetch();
		const body = await res.json();
		for (const d of body.devices ?? body.map((e: { device: object }) => e.device)) Object.assign(d, extra);
		await r.fulfill({ response: res, json: body });
	});
};

test('columns: choose, move, keep, and back to automatic', async ({ page }) => {
	await enrich(page);
	await page.goto('/#/devices');
	const heads = page.locator('table.all th');
	const labels = async () => (await heads.allInnerTexts()).map((t) => t.replace(/[▲▼\s]+$/, ''));
	await expect(heads.nth(3)).toBeVisible();
	const auto = await labels();
	expect(auto.slice(0, 2)).toEqual(['Gerät', 'Kategorie']);
	expect(auto).not.toContain('Standort');

	await page.getByRole('button', { name: 'Spalten' }).click();
	const dialog = page.getByRole('dialog');
	await dialog.getByLabel('Standort', { exact: true }).check();
	await dialog.getByLabel('Kategorie', { exact: true }).uncheck();
	// Pulled by its handle from the end to the top, over the edge of the list.
	const items = async () => (await dialog.locator('li').allInnerTexts()).map((t) => t.trim());
	const grip = dialog.getByRole('button', { name: /^Standort verschieben/ });
	await grip.scrollIntoViewIfNeeded();
	const g = (await grip.boundingBox())!;
	await page.mouse.move(g.x + 8, g.y + 8);
	await page.mouse.down();
	const top = (await dialog.locator('.columns').boundingBox())!;
	await page.mouse.move(g.x + 8, g.y - 60, { steps: 5 });
	await page.mouse.move(g.x + 8, top.y - 10, { steps: 10 });
	await expect.poll(async () => (await items())[0]).toBe('Standort');
	if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/columns-pulled.png` });
	await page.mouse.up();
	await expect(grip).toHaveAccessibleName(/Platz 1 von/);
	// Let go is let go: moving on changes nothing.
	await page.mouse.move(g.x + 8, g.y - 60, { steps: 3 });
	expect((await items())[0]).toBe('Standort');
	// With the keyboard too; the handle keeps the focus.
	await grip.press('ArrowDown');
	expect((await items())[1]).toBe('Standort');
	await expect(grip).toBeFocused();
	await grip.press('Home');
	expect((await items())[0]).toBe('Standort');
	if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/columns-drag.png` });
	await dialog.getByRole('button', { name: 'Fertig' }).click();
	const mine = ['Gerät', 'Standort', ...auto.slice(2)];
	expect(await labels()).toEqual(mine);
	await expect(page.locator('table.all tbody td:nth-child(2)').first()).toHaveText('Dachboden');
	await noSideways(page);
	await page.reload();
	await expect(heads.nth(3)).toBeVisible();
	expect(await labels()).toEqual(mine);

	await page.getByRole('button', { name: 'Spalten' }).click();
	await dialog.getByRole('button', { name: 'Automatisch' }).click();
	await page.keyboard.press('Escape');
	expect(await labels()).toEqual(auto);
});

test('a finding says which device it is about', async ({ page }) => {
	await enrich(page);
	await page.goto('/#/events');
	const facts = page.locator('article').filter({ hasText: 'umgeht unser DNS' }).getByTestId('facts');
	for (const t of ['echo-kueche.lan.example.org', '00:00:5e:00:53', 'Example Echo 9', 'Dachboden', 'Rolle Media']) await expect(facts).toContainText(t);
	await expect(facts.getByRole('link', { name: 'NetBox' })).toHaveAttribute('href', extra.link);
	await facts.locator('.kind').click();
	await expect(page.getByRole('dialog')).toContainText('Gerät einordnen');
});

test('opening a row moves no column, live reports move nothing', async ({ page }) => {
	await page.goto('/#/devices');
	await row(page, 'all', 'Kamera-Zentrale').click();
	const heads = page.locator('table.where').first().locator('th');
	await expect(heads.first()).toBeVisible();
	const at = async () => Promise.all([0, 1, 2, 3, 4, 5].map(async (i) => (await box(heads.nth(i)))[0]));
	const before = await at();
	await page.locator('.fold').first().click();
	await expect(page.getByTestId('hosts')).toBeVisible();
	expect(await at()).toEqual(before);
	await page.waitForTimeout(12_000); // at least one live report
	await expect(page.getByTestId('hosts')).toBeVisible();
	expect(await at()).toEqual(before);
});

test('the tooltip gives the numbers of a bar', async ({ page }) => {
	await page.goto('/#/devices');
	await row(page, 'all', 'Echo Küche').click();
	await page.locator('.chart').first().locator('.slot').nth(3).hover();
	await expect(page.getByRole('tooltip')).toContainText('Amazon');
});

test('a DNS server that never answers is named as such, not as bypassing', async ({ page }) => {
	await page.route(/\/api\/events$/, async (r) => {
		const res = await r.fetch();
		const body = await res.json();
		const e = body.find((x: { rule: string }) => x.rule === 'foreign_dns');
		e.data.items = [{ dest: 'DNS bei Beispielnetz', net: '2001:db8::/48', class: 'dns', up: 4000, silent: true }];
		await r.fulfill({ response: res, json: body });
	});
	await page.goto('/#/events');
	const e = page.locator('article').filter({ hasText: 'fragt einen DNS-Server, der nicht antwortet' });
	await expect(e).toContainText('bekommt keine Antwort');
	await expect(e).toContainText('alte Adresse deines eigenen Routers');
	await expect(page.locator('article').filter({ hasText: 'umgeht unser DNS' })).toHaveCount(0);
	await noSideways(page);
	if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/dns-silent.png` });
});

test('settle a finding and take it back', async ({ page }) => {
	await page.goto('/#/events');
	const e = page.locator('article').filter({ hasText: 'umgeht unser DNS' });
	await expect(e).toContainText('Google DNS');
	const button = e.locator('.btn.same');
	const before = await box(button);
	const n = await page.locator('article').count();
	await button.click();
	await expect(button).toHaveText('Rückgängig');
	expect(await box(button)).toEqual(before);
	await expect(page.locator('.bar .chip')).toHaveText(`${n - 1} offen`);
	await button.click();
	await expect(button).toHaveText('Ist in Ordnung');
	await expect(page.locator('.bar .chip')).toHaveText(`${n} offen`);
});

test('a new device: overlong name, sorted in, then details; back to a person: they are deleted', async ({ page }) => {
	const name = 'EinSehrLangerNameOhneJedesLeerzeichenDamitDieSpaltenZeigenKoennenWasSieAushalten';
	const mac = '00:00:5e:00:53:77';
	const rows = [{ d: 0, n: '198.18.3.0/24', c: 'web', h: ['ein-sehr-langer-name.unterbereich.netflix.com'], u: 5e6, r: 6e7, k: 2 }];
	await report(page, { devices: [{ mac, net: 'media', name: name.slice(0, 60) }], rows });
	await page.goto('/#/events');
	await expect(page.locator('article').filter({ hasText: 'Neues Gerät im Netz „media“' }).filter({ hasText: mac })).toBeVisible();
	await page.goto('/#/devices');
	await page.getByLabel('Geräte filtern').fill('EinSehr');
	await expect(page.locator('table.all tbody tr')).toHaveCount(1);
	await noSideways(page);
	await page.locator('.kind').click();
	await page.getByRole('dialog').getByLabel('Kategorie').selectOption('tv');
	await page.getByRole('button', { name: 'Speichern' }).click();
	await expect(page.locator('.kind')).toHaveText('Fernseher');
	await report(page, { devices: [{ mac, net: 'media', name: name.slice(0, 60) }], rows });
	await page.locator('table.all tbody tr a').click();
	await expect(row(page, 'where', 'Netflix')).toBeVisible();

	await page.getByRole('button', { name: 'Einordnen' }).click();
	await page.getByRole('dialog').locator('select').selectOption('phone');
	await expect(page.getByRole('dialog')).toContainText('endgültig gelöscht');
	await page.getByRole('button', { name: 'Speichern' }).click();
	await expect(page.locator('main')).toContainText('nur Summen gespeichert');
	await expect(page.locator('main')).not.toContainText('Netflix');

	await page.getByRole('button', { name: 'Einordnen' }).first().click();
	await page.getByText('Gerät vergessen').click();
	await page.getByRole('button', { name: 'Vergessen …' }).click();
	await page.getByRole('button', { name: 'Endgültig löschen' }).click();
	await expect(page).toHaveURL(/#\/devices/);
	await expect(page.locator('table.all')).not.toContainText('EinSehr');
});

test('settings: less detail asks first, a wrong number is refused', async ({ page }) => {
	await page.goto('/#/settings');
	const cameras = page.getByLabel('Kameras: gespeichert');
	await cameras.selectOption('off');
	await expect(page.getByRole('dialog')).toContainText('endgültig gelöscht');
	await page.getByRole('button', { name: 'Abbrechen' }).click();
	await expect(cameras).toHaveValue('services');
	const factor = page.getByLabel(/Weit mehr/);
	await factor.fill('1');
	await factor.blur();
	await expect(page.getByRole('alert')).toContainText('zwischen 2 und 1000');
	await expect(page.getByText('Es ist kein Weg eingerichtet')).toBeVisible();
	const box1 = page.getByLabel(/Ein Gerät spricht mit einem neuen Ziel/);
	const was = await box1.isChecked();
	await box1.click();
	await page.reload();
	await expect(box1).toBeChecked({ checked: !was });
	await box1.click();
});

test('the router does not count: the page says that nothing is not nothing', async ({ page }) => {
	await page.route('**/api/state', async (r) => {
		const res = await r.fetch();
		const s = await res.json();
		s.feeder.state = 'not_counting';
		await r.fulfill({ response: res, json: s });
	});
	await page.goto('/');
	await expect(page.getByRole('status').first()).toContainText('nf_conntrack_acct');
});

test('the server is away: the old numbers stay, with a word about it', async ({ page }) => {
	await page.goto('/');
	await expect(page.locator('.devs tbody tr').first()).toBeVisible();
	await page.route('**/api/overview**', (r) => r.abort());
	await page.getByRole('button', { name: '24 Std.' }).click();
	await expect(page.getByRole('alert')).toContainText('Der Server antwortet nicht');
	await expect(page.locator('.devs tbody tr').first()).toBeVisible();
	await page.unroute('**/api/overview**');
	await page.getByRole('button', { name: 'Noch einmal versuchen' }).click();
	await expect(page.getByRole('alert')).toHaveCount(0);
});

for (const [name, width, height] of [['phone', 390, 844], ['narrow', 360, 740], ['wide', 3440, 1300]] as const) {
	test.describe(name, () => {
		test.use({ viewport: { width, height }, hasTouch: name !== 'wide', isMobile: name !== 'wide' });
		test('nothing scrolls sideways, controls are large enough', async ({ page }) => {
			for (const path of ['overview', 'overview?range=1y', 'devices', 'events?show=all', 'settings', 'nirgends']) {
				await page.goto('/#/' + path);
				await expect(page.locator('main .page > *').first()).toBeVisible();
				await expect(page.getByText('Lädt …')).toHaveCount(0);
				await noSideways(page);
				if (name === 'wide') continue;
				for (const b of await page.locator('main button:visible, nav a:visible, main select:visible').all()) {
					const h = (await b.boundingBox())!.height;
					if (!(await b.evaluate((e) => e.classList.contains('lnk') || e.classList.contains('fold')))) expect(h, await b.innerText()).toBeGreaterThanOrEqual(44);
				}
			}
			await page.goto('/#/devices');
			await row(page, 'all', 'tv-schlafzimmer').locator('a').click();
			await expect(page.locator('.chart').first()).toBeVisible();
			await noSideways(page);
			await page.locator('.fold').first().click();
			await expect(page.getByTestId('hosts')).toBeVisible();
			await noSideways(page);
		});
	});
}

test('servers with their destinations stand in the overview as servers', async ({ page }) => {
	const level = async (v: string) => {
		const r = await page.request.put('/api/settings', { headers: { 'Sec-Fetch-Site': 'same-origin', Origin: new URL(page.url()).origin }, data: { levels: { server: v } } });
		expect(r.status(), await r.text()).toBe(204);
	};
	await page.goto('/');
	await level('services');
	try {
		await page.reload();
		await expect(row(page, 'devs', 'containers')).toContainText('Server');
		await expect(page.locator('main')).not.toContainText('IoT-Geräte und Fernseher');
	} finally {
		await level('totals');
	}
});

const filter = (page: import('@playwright/test').Page) => page.getByRole('button', { name: /^Kategorien: / });
const pick = (page: import('@playwright/test').Page, name: string) => page.getByRole('checkbox', { name, exact: true });

test('the overview leaves out what this browser does not want to see', async ({ page }) => {
	await page.goto('/');
	const computers = page.getByRole('cell', { name: 'Laptops / Computer' }), phones = page.getByRole('cell', { name: 'Smartphones / Tablets' });
	await expect(computers).toBeVisible();
	await expect(phones).toBeVisible();
	const wide = await box(filter(page));
	await filter(page).click();
	await pick(page, 'Laptops / Computer').uncheck();
	await pick(page, 'Smartphones / Tablets').uncheck(); // the list has stayed open
	await expect(computers).toHaveCount(0);
	await expect(phones).toHaveCount(0);
	await expect(page.getByRole('cell', { name: 'Server und Container' })).toBeVisible();
	expect(await box(filter(page))).toEqual(wide); // nothing moves
	// A category with details goes from the picture, the tables and the sum.
	const sent = page.locator('.kpi b').first();
	const before = await sent.textContent();
	await pick(page, 'Kameras').uncheck();
	await expect(row(page, 'devs', 'Kamera-Zentrale')).toHaveCount(0);
	await expect(page.locator('.flow')).not.toContainText('Kamera-Zentrale');
	await expect(sent).not.toHaveText(before!);
	await page.reload(); // it is remembered
	await expect(row(page, 'devs', 'Echo Küche')).toBeVisible();
	await expect(computers).toHaveCount(0);
	await expect(row(page, 'devs', 'Kamera-Zentrale')).toHaveCount(0);
	// All, none, all.
	await filter(page).click();
	expect(await pick(page, 'Alle').evaluate((e: HTMLInputElement) => e.indeterminate)).toBe(true);
	await pick(page, 'Alle').click();
	await expect(computers).toBeVisible();
	await expect(row(page, 'devs', 'Kamera-Zentrale')).toBeVisible();
	await pick(page, 'Alle').click();
	await expect(page.getByRole('heading', { name: 'Keine Kategorie ausgewählt' })).toBeVisible();
	await expect(pick(page, 'Kameras')).not.toBeChecked();
	expect(await box(filter(page))).toEqual(wide);
	await page.keyboard.press('Escape');
	await page.getByRole('button', { name: 'Alle auswählen' }).click();
	await expect(computers).toBeVisible();
});

test('the same filter on the page of the devices, with a choice of its own', async ({ page }) => {
	await page.goto('/#/devices');
	const rows = page.locator('table.all tbody tr');
	await expect(rows.first()).toBeVisible();
	const all = await rows.count();
	await filter(page).click();
	await page.getByRole('button', { name: 'Nur Fernseher' }).click();
	await expect(rows).toHaveCount(2);
	await expect(pick(page, 'Fernseher')).toBeChecked();
	await pick(page, 'Kameras').check();
	await expect(rows).toHaveCount(3);
	await page.reload();
	await expect(rows).toHaveCount(3);
	await page.goto('/#/overview');
	await expect(filter(page)).toHaveText('Alle Kategorien');
	await page.goto('/#/devices');
	await filter(page).click();
	await pick(page, 'Alle').click(); // some: all
	await expect(rows).toHaveCount(all);
	await pick(page, 'Alle').click(); // all: none
	await expect(page.getByRole('heading', { name: 'Nichts passt zum Filter' })).toBeVisible();
	await page.keyboard.press('Escape');
	await page.getByRole('button', { name: 'Filter leeren' }).click();
	await expect(rows).toHaveCount(all);
});

for (const view of ['overview', 'devices'])
	for (const [width, height] of [[1440, 900], [390, 844], [320, 640]])
		test(`the filter's list lies inside the window: ${view} at ${width}`, async ({ page }) => {
			await page.setViewportSize({ width, height });
			await page.goto('/#/' + view);
			await expect(page.locator('main .page .card').first()).toBeVisible();
			await filter(page).click();
			await pick(page, 'Kameras').uncheck();
			const [x, , w] = await box(page.locator('.menu'));
			expect(x).toBeGreaterThanOrEqual(0);
			expect(x + w).toBeLessThanOrEqual(width);
			await noSideways(page);
			if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/filter-${view}-${width}.png` });
		});
