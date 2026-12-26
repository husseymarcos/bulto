import { mkdirSync, rmSync, writeFileSync } from 'node:fs';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import { loadEnv, type Plugin } from 'vite';
import { defineConfig, lazyPlugins } from 'vite-plus';

// Writes public/hot while the dev server runs so the Go views load modules
// from Vite, and removes it when Vite exits so production tags return.
function appAssets(): Plugin {
    const hotFile = 'public/hot';
    const clean = () => {
        try {
            rmSync(hotFile, { force: true });
        } catch {
            // The directory may already be gone during shutdown.
        }
    };
    let signalsBound = false;
    return {
        name: 'app-assets',
        configureServer(server) {
            server.httpServer?.once('listening', () => {
                const url = (server.resolvedUrls?.local[0] ?? 'http://localhost:5173/').replace(/\/+$/, '');
                mkdirSync('public', { recursive: true });
                writeFileSync(hotFile, url);
            });
            server.httpServer?.once('close', clean);
            if (!signalsBound) {
                signalsBound = true;
                process.on('exit', clean);
                process.on('SIGINT', () => process.exit());
                process.on('SIGTERM', () => process.exit());
                process.on('SIGHUP', () => process.exit());
            }
        },
    };
}

export default defineConfig(({ command, mode, isSsrBuild }) => {
    const env = loadEnv(mode, process.cwd(), '');
    const assetUrl = (env.ASSET_URL ?? '').replace(/\/$/, '');
    return {
        base: command === 'build' ? `${assetUrl}/build/` : '',
        publicDir: false,
        build: {
            manifest: !isSsrBuild,
            ssrManifest: isSsrBuild ? 'ssr-manifest.json' : false,
            outDir: isSsrBuild ? 'bootstrap/ssr' : 'public/build',
            reportCompressedSize: false,
            assetsInlineLimit: 0,
            rolldownOptions: {
                input: isSsrBuild ? 'resources/js/ssr.tsx' : ['resources/css/app.css', 'resources/js/app.tsx'],
                ...(isSsrBuild ? { output: { entryFileNames: 'app.js' } } : {}),
            },
        },
        lint: {
            ignorePatterns: ['public/**', 'bootstrap/ssr/**', 'storage/**', 'design-lock.spec.ts', 'tests/tear/**'],
            options: { denyWarnings: true, typeAware: true, typeCheck: true },
        },
        fmt: {
            printWidth: 120,
            tabWidth: 4,
            singleQuote: true,
            ignorePatterns: ['**/*.md', 'resources/views/**'],
        },
        plugins: lazyPlugins(() => [appAssets(), react(), tailwindcss()]),
        server: {
            host: 'localhost',
            watch: { ignored: ['**/storage/**'] },
        },
        resolve: {
            alias: {
                '@': '/resources/js',
            },
        },
    };
});
