// NetBox entered on the page, against a small stand-in for one.
import { createServer, type Server } from 'node:http';
import type { AddressInfo } from 'node:net';
import { cutOff, expect, noSideways, test } from './base';

const token = '0123456789abcdef0123456789abcdef01234567';
let server: Server, url = '', broken = false;
test.beforeAll(async () => {
	const list = (results: object[]) => JSON.stringify({ count: results.length, next: null, results });
	server = createServer((req, res) => {
		if (req.headers.authorization !== `Token ${token}`) return res.writeHead(403).end('{"detail":"Invalid token"}');
		if (broken) return res.writeHead(500).end();
		const path = req.url!.split('?')[0];
		if (path === '/api/dcim/devices/')
			return res.end(list([
				{ id: 1, name: 'hall-panel', role: { name: 'Wall panel' }, location: { name: 'Hall' } },
				{ id: 2, name: 'attic-camera', role: { name: 'Camera' } }
			]));
		if (path === '/api/dcim/interfaces/') return res.end(list([{ device: { id: 1 }, mac_address: '00:00:5E:00:53:17' }]));
		res.end(list([]));
	}).listen(0, '127.0.0.1');
	await new Promise((r) => server.once('listening', r));
	url = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});
test.afterAll(() => server.close());

test('connect, a role becomes a category, NetBox goes away, switch it off', async ({ page }) => {
	const card = page.getByTestId('netbox'), dialog = page.getByRole('dialog');
	await page.goto('/#/settings');
	await expect(card).toContainText('Not connected');
	await card.getByRole('button', { name: 'Connect' }).click();
	const test_ = dialog.getByRole('button', { name: 'Test connection' });
	await expect(test_).toBeDisabled();
	await dialog.getByLabel(/^Address/).fill(url);
	await expect(dialog).toContainText('unencrypted');
	await dialog.getByLabel(/^Address/).fill(url.replace('http:', 'https:'));
	await expect(dialog).not.toContainText('unencrypted');
	await dialog.getByLabel(/^Token/).fill('9'.repeat(40));
	await test_.click();
	await expect(dialog.getByRole('alert')).toContainText('HTTPS is not spoken there');
	await dialog.getByLabel(/^Address/).fill(url + '/');
	await test_.click();
	await expect(dialog.getByRole('alert')).toContainText('NetBox refuses the token');
	await dialog.getByRole('button', { name: 'Save' }).click(); // not stored either
	await expect(dialog.getByRole('alert')).toContainText('NetBox refuses the token');
	await dialog.getByLabel(/^Token/).fill(token);
	await test_.click();
	await expect(dialog.getByRole('status')).toContainText('found 2 devices and 0 virtual machines');
	if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/netbox-works.png` });
	await dialog.getByRole('button', { name: 'Save' }).click();
	await expect(dialog).toHaveCount(0);
	await expect(card).toContainText('2 entries, just now');
	await expect(card).toContainText(url);

	// The token does not come back, and its field says that there is one.
	expect(await (await page.request.get('/api/settings')).text()).not.toContain(token);
	await card.getByRole('button', { name: 'Change' }).click();
	await expect(dialog.getByLabel(/^Token/)).toHaveValue('');
	await expect(dialog.getByLabel(/^Token/)).toHaveAttribute('placeholder', /stored/);
	await test_.click();
	await expect(dialog.getByRole('status')).toContainText('It works');
	await dialog.getByLabel(/^Address/).fill('https://other.example.org');
	await expect(test_).toBeDisabled(); // another address: the token again
	await dialog.getByRole('button', { name: 'Cancel' }).click();

	await card.getByLabel('Category of the role Wall panel').selectOption({ label: 'Other IoT device' });
	await expect(card.getByLabel('Category of the role Wall panel')).toHaveValue('thing');
	if (process.env.E2E_SHOTS) {
		await card.scrollIntoViewIfNeeded();
		await page.screenshot({ path: `${process.env.E2E_SHOTS}/netbox-card.png` });
	}
	await page.goto('/#/devices?q=hall');
	await expect(page.locator('table.all tbody tr')).toHaveCount(1);
	await expect(page.locator('table.all .kind')).toHaveText('Other IoT device');

	// Fewer details need a yes: no keeps everything.
	await page.goto('/#/settings');
	await card.getByLabel('Category of the role Wall panel').selectOption('');
	await expect(dialog).toContainText('devices affected: 1.');
	await dialog.getByRole('button', { name: 'Cancel' }).click();
	await expect(card.getByLabel('Category of the role Wall panel')).toHaveValue('thing');

	await page.setViewportSize({ width: 360, height: 740 });
	await noSideways(page);
	expect(await cutOff(page)).toEqual([]);
	if (process.env.E2E_SHOTS) {
		await card.scrollIntoViewIfNeeded();
		await page.screenshot({ path: `${process.env.E2E_SHOTS}/netbox-card-phone.png` });
	}

	await card.getByRole('button', { name: 'Switch off' }).click();
	await dialog.getByRole('checkbox').check();
	await dialog.getByRole('button', { name: 'Switch off' }).click();
	await expect(dialog).toContainText('deleted for good');
	await dialog.getByRole('button', { name: 'Change and delete' }).click();
	await expect(dialog).toHaveCount(0);
	await expect(card).toContainText('Not connected');
	await page.goto('/#/devices?q=hall');
	await expect(page.locator('table.all tbody tr')).toHaveCount(0);
});

test('what the server sets is only shown', async ({ page }) => {
	await page.route('**/api/settings', async (r) => {
		const res = await r.fetch(), body = await res.json();
		Object.assign(body.netbox, { on: true, url: 'https://netbox.example.org', has_token: true, fixed: true, fixed_roles: true, at: new Date().toISOString(), entries: 12, roles: [{ role: 'Camera', kind: 'camera', entries: 3 }], error: 'NetBox answers with 500' });
		await r.fulfill({ response: res, json: body });
	});
	await page.goto('/#/settings');
	const card = page.getByTestId('netbox');
	await expect(card).toContainText('PH_NETBOX_URL');
	await expect(card).toContainText('PH_ROLE_KINDS');
	await expect(card).toContainText('the entries read last go on counting');
	await expect(card.locator('button, select')).toHaveCount(0);
});
