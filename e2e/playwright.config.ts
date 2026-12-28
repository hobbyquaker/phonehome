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
		baseURL: `http://127.0.0.1:${port}`,
		locale: 'de-DE',
		timezoneId: 'Europe/Berlin',
		viewport: { width: 1440, height: 900 },
		colorScheme: 'dark',
		trace: 'retain-on-failure'
	},
	webServer: {
		command: `../scripts/demo "${process.env.E2E_DIR}"`,
		env: { PH_LISTEN: `127.0.0.1:${port}` },
		// Not a look at the port: under WSL a connection to a closed port hangs instead of being refused.
		wait: { stderr: /phonehome is running/ },
		timeout: 180_000,
		gracefulShutdown: { signal: 'SIGTERM', timeout: 10_000 },
		stdout: 'ignore',
		stderr: 'ignore'
	}
});
