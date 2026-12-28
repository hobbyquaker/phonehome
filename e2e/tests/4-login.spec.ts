// Signing in with the one password, over HTTPS as in a house. Every test comes from an address of its own, because wrong passwords are counted by address.
import type { Page } from '@playwright/test';
import { expect, test } from './base';

const from = (page: Page, address: string) => page.setExtraHTTPHeaders({ 'X-Test-From': address });
async function fill(page: Page, password: string) {
	await page.getByLabel('User name').fill('me');
	await page.getByLabel('Password').fill(password);
	await page.getByRole('button', { name: 'Sign in' }).click();
}
const inside = (page: Page) => page.getByRole('navigation');

test('wrong, right, still in after a reload, out', async ({ page }) => {
	await from(page, '192.0.2.1');
	await page.goto('/#/settings');
	await expect(page.getByLabel('User name')).toHaveAttribute('autocomplete', 'username');
	await expect(page.getByLabel('Password')).toHaveAttribute('autocomplete', 'current-password');
	await fill(page, 'wrong');
	await expect(page.getByRole('alert')).toContainText('The name or the password is wrong');
	await expect(page.getByLabel('Password')).toBeFocused();
	await expect(page.getByLabel('Password')).toHaveValue('');
	await expect(page.getByLabel('User name')).toHaveValue('me');
	await page.getByLabel('Password').fill('correct horse battery');
	await page.keyboard.press('Enter');
	await expect(inside(page)).toBeVisible();
	await expect(page).toHaveURL(/#\/settings$/); // where they wanted to go, and nothing typed in the address
	const cookie = (await page.context().cookies()).find((c) => /session/.test(c.name))!;
	expect([cookie.httpOnly, cookie.secure, cookie.sameSite]).toEqual([true, true, 'Lax']);
	await page.reload();
	await expect(inside(page)).toBeVisible();
	await page.getByRole('button', { name: 'Menu' }).click();
	await page.getByRole('button', { name: 'Sign out' }).click();
	await expect(page.getByLabel('Password')).toBeVisible();
	// The old session is over on the server, too.
	await page.context().addCookies([cookie]);
	expect((await page.request.get('/api/state')).status()).toBe(401);
});

test('too many wrong ones: the right one has to wait, too', async ({ page }) => {
	await from(page, '192.0.2.2');
	await page.goto('/');
	for (let i = 0; i < 5; i++) {
		await fill(page, 'wrong ' + i);
		await expect(page.getByRole('alert')).toContainText('wrong');
		await expect(page.getByRole('button', { name: 'Sign in' })).toBeEnabled();
	}
	await fill(page, 'correct horse battery');
	await expect(page.getByRole('alert')).toContainText('Too many tries. Please try again in 15 minutes.');
	await expect(inside(page)).toHaveCount(0);
});

for (const [name, width, height] of [['desktop', 1280, 800], ['phone', 390, 844], ['narrow', 320, 640]] as const)
	for (const locale of ['en-GB', 'de-DE'])
		test.describe(`${name} ${locale}`, () => {
			test.use({ viewport: { width, height }, locale, hasTouch: width < 800, isMobile: width < 800 });
			test('the form fits', async ({ page }) => {
				await page.goto('/');
				const button = page.getByRole('button', { name: locale === 'de-DE' ? 'Anmelden' : 'Sign in' });
				await expect(button).toBeVisible();
				expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBe(0);
				if (width < 800) for (const l of [button, ...(await page.locator('.login input').all())]) expect((await l.boundingBox())!.height).toBeGreaterThanOrEqual(44);
				if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/login-${locale}-${width}.png` });
			});
		});
