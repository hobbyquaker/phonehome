// The pictures of the README, from the invented household: README_SHOTS=<directory> npx playwright test 8-readme
import { expect, test, texts } from './base';
const to = process.env.README_SHOTS;
test.skip(!to, 'README_SHOTS is not set');

for (const [size, width, height] of [['', 1280, 800], ['phone-', 390, 844]] as const)
	for (const theme of ['dark', 'light'] as const)
		test.describe(`${size}${theme}`, () => {
			test.use({ viewport: { width, height }, deviceScaleFactor: size ? 2 : 1.5, colorScheme: theme, hasTouch: !!size, isMobile: !!size });
			test('pictures', async ({ page }) => {
				const t = texts();
				const shot = async (name: string, high = height) => {
					await page.setViewportSize({ width, height: size ? (name === 'overview' ? 825 : height) : high }); // so that the picture ends between two cards or rows
					await expect(page.getByText(t.common.loading)).toHaveCount(0);
					await expect(page.locator('.page.old')).toHaveCount(0);
					await page.mouse.move(0, 0);
					await expect(page.getByRole('tooltip')).toHaveCount(0);
					await page.screenshot({ path: `${to}/${test.info().project.name === 'de' ? 'de/' : ''}${size}${name}${theme === 'light' ? '-light' : ''}.png` });
				};
				// The demo has neither a DNS nor a sign-in: the column would be empty, and the warning is not what the pictures are about.
				await page.addInitScript((c) => localStorage.setItem('device-columns', c), JSON.stringify({ order: [], shown: ['kind', 'ip', 'mac', 'up', 'down', 'seen'] }));
				const open = async (path: string) => {
					await page.goto('/#/' + path);
					await expect(page.locator('main .page .card').first()).toBeVisible();
					await page.getByTestId('dev-banner').evaluateAll((all) => all.forEach((e) => e.remove()));
				};
				await open('overview');
				// One name of the demo is there to test the width of the columns.
				const renamed = await page.evaluate(async (name) => {
					const { devices } = await (await fetch('/api/devices?range=7d')).json();
					const d = devices.find((x: { name: string }) => /^tv-(schlafzimmer|bedroom)/.test(x.name));
					if (!d) return 204;
					return (await fetch(`/api/devices/${d.id}`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name, kind: 'tv' }) })).status;
				}, test.info().project.name === 'de' ? 'Fernseher Schlafzimmer' : 'TV bedroom');
				expect(renamed).toBe(204);
				await open('overview');
				await shot('overview', 730);
				await open('overview?range=30d&group=speaker');
				await shot('group', 722);
				await open('events');
				await shot('events', 715);
				if (!size) {
					await open('overview?range=30d&group=console&dir=down');
					await shot('consoles', 722);
					await open('devices');
					await shot('devices', 870);
					await open('settings');
					await shot('settings');
					// Only the card with the keys for dashboards; they are deleted again.
					const card = page.getByTestId('access');
					const keys = test.info().project.name === 'de' ? [['Wandtablet', 'dests'], ['Leitstand', 'devices']] : [['Wall tablet', 'dests'], ['Home Assistant', 'devices']];
					await page.evaluate(async (keys) => {
						for (const [name, scope] of keys) {
							const r = await fetch('/api/read-tokens', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name, scope }) });
							await fetch('/read/v1/destinations', { headers: { Authorization: `Bearer ${(await r.json()).token}` } });
						}
					}, keys);
					await page.reload();
					await expect(card.getByRole('listitem')).toHaveCount(2);
					await card.screenshot({ path: `${to}/${test.info().project.name === 'de' ? 'de/' : ''}access${theme === 'light' ? '-light' : ''}.png` });
					await page.evaluate(async () => {
						for (const x of (await (await fetch('/api/settings')).json()).access) await fetch(`/api/read-tokens/${x.id}`, { method: 'DELETE' });
					});
				}
				await open('devices');
				await page.locator('table.all tbody tr').filter({ hasText: /Fernseher Wohnzimmer|TV living room/ }).locator('a').click();
				await expect(page.locator('.chart').first()).toBeVisible();
				await page.getByRole('button', { name: t.time.ranges['30d'] }).click();
				await shot('device');
			});
		});
