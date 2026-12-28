// The keys for dashboards: seen once, work at once, deleted at once.
import { cutOff, expect, noSideways, test } from './base';

const read = (page: import('@playwright/test').Page, token: string) => page.request.get('/read/v1/destinations', { headers: { Authorization: `Bearer ${token}` } });

test('make a key, copy it, use it, delete it', async ({ page, context }) => {
	const card = page.getByTestId('access'), dialog = page.getByRole('dialog');
	const shot = async (name: string) => {
		if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/access-${name}.png` });
	};
	await context.grantPermissions(['clipboard-read', 'clipboard-write']);
	await page.goto('/#/settings');
	await card.scrollIntoViewIfNeeded();
	await expect(card).toContainText('There is none yet');
	await shot('empty');
	expect((await read(page, 'x')).status()).toBe(404);

	const make = async (name: string, scope: RegExp) => {
		await card.getByRole('button', { name: 'Create token' }).click();
		await expect(dialog.getByLabel(/^Name/)).toBeFocused();
		await dialog.getByLabel(/^Name/).fill(name);
		await dialog.getByRole('radio', { name: scope }).check();
		await shot('add');
		await dialog.getByRole('button', { name: 'Create' }).click();
		await expect(dialog).toContainText('shown only this once');
		return dialog.getByLabel('Token', { exact: true }).inputValue();
	};
	const wall = await make('Wall tablet', /Destinations in total/);
	expect(wall).toMatch(/^ph_[\w-]{43}$/);
	const copy = dialog.getByRole('button', { name: 'Copy the token' });
	await expect(copy).toBeFocused();
	await page.keyboard.press('Escape'); // not copied yet: it would be lost
	await expect(dialog).toBeVisible();
	const before = await copy.boundingBox();
	await copy.click();
	await expect(copy).toHaveText('Copied');
	expect(await copy.boundingBox()).toEqual(before);
	expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(wall);
	await shot('made');
	expect(await cutOff(page)).toEqual([]);
	await dialog.getByRole('button', { name: 'Copy the example' }).click();
	const example = await page.evaluate(() => navigator.clipboard.readText());
	expect(example).toBe(`curl -H "Authorization: Bearer ${wall}" ${new URL(page.url()).origin}/read/v1/destinations`);
	await page.keyboard.press('Escape');
	await expect(dialog).toHaveCount(0);
	await expect(card).toContainText('never used');
	expect(await page.content()).not.toContain(wall);

	const first = await read(page, wall);
	expect(first.status()).toBe(200);
	expect(await first.json()).not.toHaveProperty('busy');

	// a browser that does not let us copy
	await page.evaluate(() => (navigator.clipboard.writeText = () => Promise.reject(new Error('no'))));
	const long = 'Ein-sehr-langer-Name-ohne-Leerzeichen-für-ein-Dashboard-oben';
	const all = await make(long, /Single devices too/);
	await dialog.getByRole('button', { name: 'Copy the token' }).click();
	await expect(dialog.getByRole('status')).toContainText('copy it by hand');
	expect(await page.evaluate(() => getSelection()!.toString() || (document.activeElement as HTMLTextAreaElement).value)).toBeTruthy();
	await dialog.getByRole('button', { name: 'Done' }).click();
	expect((await read(page, all)).status()).toBe(200); // what is in it depends on the clock here; access_test.go looks at that

	await page.reload();
	await expect(card).toContainText('last used just now');
	expect(await (await page.request.get('/api/settings')).text()).not.toContain('ph_');
	await card.scrollIntoViewIfNeeded();
	await shot('list');

	await card.getByRole('button', { name: 'Create token' }).click(); // the same name
	await dialog.getByLabel(/^Name/).fill('wall TABLET');
	await dialog.getByRole('button', { name: 'Create' }).click();
	await expect(dialog.getByRole('alert')).toContainText('already a token');
	await page.keyboard.press('Escape');

	for (const [width, scheme] of [[390, 'light'], [360, 'dark']] as const) {
		await page.setViewportSize({ width, height: 800 });
		await page.emulateMedia({ colorScheme: scheme });
		await noSideways(page);
		expect(await cutOff(page)).toEqual([]);
		await card.scrollIntoViewIfNeeded();
		await shot(`list-${width}`);
	}

	await card.getByRole('button', { name: 'Delete the token Wall tablet' }).click();
	await expect(dialog).toContainText('“Wall tablet” stops working at once');
	await shot('delete');
	await dialog.getByRole('button', { name: 'Cancel' }).click();
	expect((await read(page, wall)).status()).toBe(200);
	await card.getByRole('button', { name: 'Delete the token Wall tablet' }).click();
	await dialog.getByRole('button', { name: 'Delete' }).click();
	await expect(dialog).toHaveCount(0);
	expect((await read(page, wall)).status()).toBe(401);
	expect((await read(page, all)).status()).toBe(200);
	await card.getByRole('button', { name: `Delete the token ${long}` }).click();
	await dialog.getByRole('button', { name: 'Delete' }).click();
	await expect(card).toContainText('There is none yet');
	expect((await read(page, all)).status()).toBe(404);
});

test('what the server sets is only shown', async ({ page }) => {
	await page.route('**/api/settings', async (r) => {
		const res = await r.fetch(), body = await res.json();
		body.access = [{ id: 0, name: 'PH_READ_TOKEN_FILE', scope: 'listed', fixed: true, created: null, used: null }];
		await r.fulfill({ response: res, json: body });
	});
	await page.goto('/#/settings');
	const row = page.getByTestId('access').getByRole('listitem');
	await expect(row).toContainText('Devices in PH_READ_DEVICES · set on the server · not used since the start');
	await expect(row.getByRole('button')).toHaveCount(0);
});
