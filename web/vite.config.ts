import { svelte } from '@sveltejs/vite-plugin-svelte';
import { defineConfig } from 'vite';
import { bundledPackages } from './bundled-packages';

const backend = process.env.PH_BACKEND ?? 'http://127.0.0.1:8096';

export default defineConfig({
	plugins: [bundledPackages(), svelte()],
	// Nothing inline: the page runs under a content security policy without exceptions.
	build: { outDir: 'build', assetsInlineLimit: 0, modulePreload: { polyfill: false }, target: 'es2023', chunkSizeWarningLimit: 700 },
	server: { port: 5176, strictPort: true, proxy: { '/api': backend, '/auth': backend } }
});
