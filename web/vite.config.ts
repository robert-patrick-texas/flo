/**
 * How the web pages are built: static files with one fallback page, which flo-api serves outside /api/.
 * While you work on a page, `npm --prefix web run dev` sends /api/ to the mock API, or to FLO_API_URL.
 */
import { sveltekit } from '@sveltejs/kit/vite';
import adapter from '@sveltejs/adapter-static';
import { defineConfig } from 'vitest/config';
import { announcerWithoutStyle } from './scripts/announcer.ts';

export default defineConfig({
	plugins: [
		announcerWithoutStyle(),
		sveltekit({
			adapter: adapter({ fallback: 'index.html', precompress: true }),
			paths: { relative: false },
			// Two builds of one commit are the same, byte for byte.
			version: { name: process.env['SOURCE_DATE_EPOCH'] ?? 'dev', pollInterval: 0 },
			compilerOptions: { runes: true }
		})
	],
	build: { sourcemap: false, chunkSizeWarningLimit: 600 },
	server: {
		host: '127.0.0.1',
		proxy: { '/api/': { target: process.env['FLO_API_URL'] ?? 'http://127.0.0.1:8480' } }
	},
	test: { include: ['src/**/*.test.ts', 'scripts/**/*.test.js'], environment: 'node' }
});
