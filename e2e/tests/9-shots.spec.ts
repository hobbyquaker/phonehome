// Pictures to look at: E2E_SHOTS=<directory> make e2e
import { expect, test } from './base';
const to = process.env.E2E_SHOTS;
test.skip(!to, 'E2E_SHOTS is not set');

for (const [size, width, height] of [['desktop', 1440, 900], ['phone', 390, 844], ['wide', 3000, 1300]] as const)
	for (const theme of ['dark', 'light'] as const) {
		if (size === 'wide' && theme === 'light') continue;
		test.describe(`${size} ${theme}`, () => {
			test.use({ viewport: { width, height }, colorScheme: theme, hasTouch: size === 'phone', isMobile: size === 'phone' });
			test('pictures', async ({ page }) => {
				const shot = async (name: string) => {
					await expect(page.getByText('Lädt …')).toHaveCount(0);
					await expect(page.locator('.page.old')).toHaveCount(0);
					await page.screenshot({ path: `${to}/${size}-${theme}-${name}.png` });
				};
				const open = async (path: string, name: string) => {
					await page.goto('/#/' + path);
					await expect(page.locator('main .page .card').first()).toBeVisible();
					await shot(name);
				};
				await open('overview', 'overview');
				await page.getByRole('button', { name: 'Empfangen' }).click();
				await shot('overview-received');
				await page.getByRole('button', { name: 'Gesendet' }).click();
				await page.locator('main').evaluate((m) => m.scrollTo(0, 560));
				await shot('overview-below');
				await open('overview?group=tv', 'group');
				await open('devices', 'devices');
				await page.getByRole('button', { name: 'Spalten' }).click();
				await shot('columns');
				await page.keyboard.press('Escape');
				await page.locator('table.all tbody tr').filter({ hasText: 'Fernseher Wohnzimmer' }).locator('a').click();
				await expect(page.locator('.chart').first()).toBeVisible();
				await page.getByRole('button', { name: '30 Tage' }).click();
				await shot('device');
				await page.locator('.fold').first().click();
				await expect(page.getByTestId('hosts')).toBeVisible();
				await page.getByTestId('hosts').scrollIntoViewIfNeeded();
				await shot('device-names');
				await page.getByRole('button', { name: 'Einordnen' }).click();
				await shot('edit');
				await page.keyboard.press('Escape');
				await open('events', 'events');
				await open('settings', 'settings');
				await page.locator('main').evaluate((m) => m.scrollTo(0, 900));
				await shot('settings-below');
			});
		});
	}
