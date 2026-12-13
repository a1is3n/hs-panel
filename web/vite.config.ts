import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { defineConfig } from 'vite';

// The UI is a static SPA embedded in the Go binary. In `npm run dev`, API calls
// are proxied to a locally running `hs-panel serve` (see Makefile: dev-run).
export default defineConfig({
	plugins: [
		tailwindcss(),
		sveltekit({
			compilerOptions: {
				runes: ({ filename }) =>
					filename.split(/[/\\]/).includes('node_modules') ? undefined : true
			},
			adapter: adapter({ fallback: 'index.html', strict: true })
		})
	],
	server: {
		proxy: { '/api': 'http://127.0.0.1:8480' }
	}
});
