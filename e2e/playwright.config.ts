import { mkdtempSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { defineConfig, devices } from '@playwright/test';

// Against the real program and the invented household of scripts/demo, in a new temporary directory for every run.
// Under WSL a browser that knows the display of Windows draws no frames while that one sleeps, and every click waits for ever.
delete process.env.DISPLAY;
delete process.env.WAYLAND_DISPLAY;
// The tests share the server: one worker, in order.
process.env.E2E_DIR ??= mkdtempSync(join(tmpdir(), 'phonehome-e2e-'));
const port = Number(process.env.E2E_PORT ?? 18196);

const dir = process.env.E2E_DIR;

// The household in German and in English, each with a server of its own, and one server with a password.
const demo = (lang: 'de' | 'en', at: number) => ({
	command: `../scripts/demo "${dir}/${lang}"`,
	env: { PH_LISTEN: `127.0.0.1:${at}`, DEMO_LANG: lang },
	...started
});
const started = {
	// Not a look at the port: under WSL a connection to a closed port hangs instead of being refused.
	wait: { stderr: /phonehome is running/ },
	timeout: 180_000,
	gracefulShutdown: { signal: 'SIGTERM', timeout: 10_000 },
	stdout: 'ignore',
	stderr: 'ignore'
} as const;
const both = ['2-both', '8-readme', '9-shots'];
const files = (list: string[]) => list.map((f) => `**/${f}.spec.ts`);

export default defineConfig({
	testDir: './tests',
	outputDir: './test-results',
	workers: 1,
	retries: 0,
	timeout: 60_000,
	expect: { timeout: 10_000 },
	reporter: [['list']],
	use: {
		...devices['Desktop Chrome'],
		timezoneId: 'Europe/Berlin',
		viewport: { width: 1440, height: 900 },
		colorScheme: 'dark',
		trace: 'retain-on-failure'
	},
	projects: [
		{ name: 'de', testMatch: files(['1-page', ...both]), use: { baseURL: `http://127.0.0.1:${port}`, locale: 'de-DE' } },
		{ name: 'en', testMatch: files(['3-netbox', '5-access', ...both]), use: { baseURL: `http://127.0.0.1:${port + 1}`, locale: 'en-US' } },
		{ name: 'login', testMatch: files(['4-login']), use: { baseURL: `https://localhost:${port + 2}`, locale: 'en-GB', ignoreHTTPSErrors: true } }
	],
	webServer: [demo('de', port), demo('en', port + 1), { command: `node login-server.mjs "${dir}/login" ${port + 2}`, ...started }]
});
