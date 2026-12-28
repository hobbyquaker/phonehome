// What has to hold in German and in English: the layout, and that no word of the other language is left.
import { de } from '../../web/src/lib/text/de';
import { en } from '../../web/src/lib/text/en';
import { cutOff, expect, noSideways, test, texts } from './base';

const views = ['overview', 'overview?range=1y&dir=down', 'overview?group=tv', 'devices', 'events?show=all', 'settings', 'nowhere'];
// Words of the page and of the server that only one of the languages has.
const other = { de: /\b(the|Devices|Overview|Sent|Received|Unknown|and|usually|today|yesterday|counting|Speaker)\b/, en: /[äöüßÄÖÜ„]|\b(und|der|die|das|nicht|Gerät|Unbekannt|Gesendet|Empfangen|heute|gestern|vor \d|Uhrzeit)\b/ };

for (const [name, width, height] of [['desktop', 1440, 900], ['small desktop', 1100, 750], ['phone', 390, 844], ['narrow', 360, 740]] as const)
	test.describe(name, () => {
		const touch = width < 800;
		test.use({ viewport: { width, height }, hasTouch: touch, isMobile: touch });
		test('every page fits, in one language', async ({ page }) => {
			const t = texts(), lang = t === de ? 'de' : 'en';
			const look = async (what: string) => {
				await expect(page.getByText(t.common.loading)).toHaveCount(0);
				await expect(page.locator('.page.old')).toHaveCount(0);
				await noSideways(page);
				expect(await cutOff(page), what).toEqual([]);
				const text = await page.locator('body').innerText();
				expect(text.match(other[lang])?.[0], `${what}: ${text.slice(Math.max(0, (text.match(other[lang])?.index ?? 0) - 40), (text.match(other[lang])?.index ?? 0) + 40)}`).toBeUndefined();
			};
			for (const v of views) {
				await page.goto('/#/' + v);
				await expect(page.locator('main .page > *').first()).toBeVisible();
				await look(v);
			}
			await expect(page.locator('html')).toHaveAttribute('lang', lang);
			// the dialogs for a key, with the key in it
			await page.goto('/#/settings');
			const card = page.getByTestId('access'), dialog = page.getByRole('dialog');
			await card.getByRole('button', { name: t.access.add }).click();
			await look('new key');
			await dialog.getByRole('textbox').fill('Tablet');
			await dialog.getByRole('button', { name: t.access.create }).click();
			await expect(dialog).toContainText(t.access.once);
			await look('key');
			await dialog.getByRole('button', { name: t.common.done }).click();
			await look('keys');
			await card.getByRole('button', { name: t.access.removeOne('Tablet') }).click();
			await look('delete key');
			await dialog.getByRole('button', { name: t.access.removeDo }).click();
			await expect(card.getByRole('listitem')).toHaveCount(0);
			await page.goto('/#/devices');
			await page.locator('table.all tbody tr .kind').first().click();
			await look('edit');
			await page.keyboard.press('Escape');
			await page.getByRole('button', { name: t.columns.title }).click();
			await look('columns');
			await page.keyboard.press('Escape');
			await page.locator('table.all tbody tr a').filter({ hasText: /Echo/ }).first().click();
			await page.locator('.fold').first().click();
			await expect(page.getByTestId('hosts')).toBeVisible();
			await look('device');
			await page.goto('/#/settings');
			await page.getByRole('button', { name: t.netbox.setUp }).click();
			await page.getByText(t.netbox.ca).click();
			await look('netbox');
			if (touch) for (const b of await page.locator('.modal button:visible, .modal input:visible').all()) expect((await b.boundingBox())!.height).toBeGreaterThanOrEqual(44);
			if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/netbox-${lang}-${width}.png` });
		});
	});

test('the other language: chosen in the settings, kept by this browser', async ({ page }) => {
	const t = texts(), [mine, label, theirs] = t === de ? [de, 'English', en] : [en, 'Deutsch', de];
	await page.goto('/#/settings');
	await page.getByRole('group', { name: mine.settings.languagePage }).getByRole('button', { name: label }).click();
	await expect(page.getByRole('heading', { name: theirs.app.settings, exact: true })).toBeVisible();
	await page.goto('/#/overview');
	await expect(page.getByRole('heading', { name: theirs.overview.title })).toBeVisible();
	await expect(page.locator('html')).toHaveAttribute('lang', theirs === de ? 'de' : 'en');
	// What the server says follows, too.
	await page.goto('/#/device/999999');
	await expect(page.getByRole('alert')).toContainText(theirs === de ? 'Nicht gefunden' : 'Not found');
	// The language of messages is another choice and has stayed.
	await page.goto('/#/settings');
	await expect(page.getByRole('group', { name: theirs.settings.languageMessages }).getByRole('button', { name: label })).toHaveAttribute('aria-pressed', 'false');
});

test('the language of messages is a setting of the server', async ({ page }) => {
	const t = texts(), [was, now] = t === de ? ['Deutsch', 'English'] : ['English', 'Deutsch'];
	await page.goto('/#/settings');
	const group = page.getByRole('group', { name: t.settings.languageMessages });
	await group.getByRole('button', { name: now }).click();
	await expect(group.getByRole('button', { name: now })).toHaveAttribute('aria-pressed', 'true');
	await page.reload();
	await expect(group.getByRole('button', { name: now })).toHaveAttribute('aria-pressed', 'true');
	await expect(page.getByRole('heading', { name: t.app.settings, exact: true })).toBeVisible();
	await group.getByRole('button', { name: was }).click();
	await expect(group.getByRole('button', { name: was })).toHaveAttribute('aria-pressed', 'true');
});

for (const [locale, lang] of [['de-AT', 'de'], ['fr-FR', 'en'], ['en-US', 'en']] as const)
	test.describe(locale, () => {
		test.use({ locale });
		test('a browser gets its language without asking', async ({ page }) => {
			await page.goto('/');
			await expect(page.getByRole('heading', { name: (lang === 'de' ? de : en).overview.title })).toBeVisible();
		});
	});
