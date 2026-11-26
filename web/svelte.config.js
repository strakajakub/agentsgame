import adapter from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';

/** @type {import('@sveltejs/kit').Config} */
const config = {
	preprocess: vitePreprocess(),
	kit: {
		// The Go server embeds this folder and serves index.html for every unknown path (SPA).
		adapter: adapter({
			pages: '../server/static',
			assets: '../server/static',
			fallback: 'index.html',
			strict: false
		})
	}
};

export default config;
