import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { de } from '../../web/src/lib/text/de';
import { en } from '../../web/src/lib/text/en';
import { test as base, expect, type Locator, type Page } from '@playwright/test';

export { expect };

/** The texts of the page in the language of the project. */
export const texts = () => (test.info().project.name === 'de' ? de : en);

/** Every page is watched: an error in the console or a breach of the content security policy fails the test. */
export const test = base.extend<{ page: Page }>({
	page: async ({ page }, use) => {
		const bad: string[] = [];
		page.on('console', (m) => {
			if (m.type() === 'error' && !/Failed to load resource/.test(m.text())) bad.push(m.text());
		});
		page.on('pageerror', (e) => bad.push(String(e)));
		await page.addInitScript(() => addEventListener('securitypolicyviolation', (e) => console.error('CSP', e.violatedDirective, e.blockedURI, e.sourceFile, e.lineNumber)));
		await use(page);
		expect(bad).toEqual([]);
	}
});

const token = () => readFileSync(join(process.env.E2E_DIR!, 'de', 'token'), 'utf8').trim();
let seq = 0;
/** Plays the feeder for something the demo does not do. */
export async function report(page: Page, more: { devices: object[]; rows?: object[]; status?: object }) {
	const now = Math.floor(Date.now() / 1000);
	const r = await page.request.post('/feed/v1', {
		headers: { Authorization: `Bearer ${token()}` },
		data: { v: 1, run: 'e2e0e2e0e2e0e2e0', seq: ++seq + now, from: now - 60, to: now, status: { acct: true, events: true, names: true, entries: 100, round_ms: 60, ...more.status }, devices: more.devices, rows: more.rows ?? [] }
	});
	expect(r.status(), await r.text()).toBe(200);
}

export const box = async (l: Locator) => {
	const b = (await l.boundingBox())!;
	return [b.x, b.y, b.width, b.height].map(Math.round);
};
export const noSideways = async (page: Page) => {
	expect(await page.evaluate(() => [document.documentElement.scrollWidth - innerWidth, document.querySelector('main')!.scrollWidth - document.querySelector('main')!.clientWidth])).toEqual([0, 0]);
};
/** Words that are cut off although nothing about them is long: buttons, tabs, headings of tables. */
export const cutOff = (page: Page) =>
	page.evaluate(() =>
		[...document.querySelectorAll<HTMLElement>('button, nav a .t, th, th span, .btn, h1, h2, .kpi small, .kpi .l, .chip, dt, select')]
			.filter((e) => e.offsetParent && e.clientWidth && !e.closest('svg') && !e.classList.contains('fold') && !e.classList.contains('kind') && !e.closest('td') && (e.scrollWidth > e.clientWidth + 1 || (getComputedStyle(e).whiteSpace === 'nowrap' && e.parentElement!.clientWidth && e.getBoundingClientRect().right > innerWidth + 1)))
			.map((e) => e.innerText || e.tagName)
	);
