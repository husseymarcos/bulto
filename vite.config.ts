import inertia from '@inertiajs/vite';
import tailwindcss from '@tailwindcss/vite';
import react from '@vitejs/plugin-react';
import laravel from 'laravel-vite-plugin';
import { defineConfig, lazyPlugins } from 'vite-plus';

// lucide-react's barrel re-exports ~1700 icons; rewriting named imports to the
// per-icon modules keeps Rolldown from transforming the whole icon set on every
// build. Non-icon exports stay on the barrel; an icon without a per-icon file
// fails the build loudly at resolve time instead of silently bundling wrong.
function lucideIconPath(name: string): string {
    const kebab = name
        .replace(/([A-Z]+)([A-Z][a-z])/g, '$1-$2')
        .replace(/([a-z0-9])([A-Z])/g, '$1-$2')
        .replace(/([A-Za-z])([0-9])/g, '$1-$2')
        .replace(/([0-9])([A-Za-z])/g, '$1-$2')
        .toLowerCase();
    return `lucide-react/dist/esm/icons/${kebab}.js`;
}

const lucideDirectIcons = {
    name: 'lucide-direct-icons',
    enforce: 'pre' as const,
    transform(code: string, id: string) {
        if (!/\.[tj]sx?$/.test(id.split('?')[0]) || !code.includes('lucide-react')) return;
        return code.replace(/import\s*\{([^}]+)\}\s*from\s*(['"])lucide-react\2;?/g, (statement, names: string) => {
            const direct: string[] = [];
            const barrel: string[] = [];
            for (const raw of names.split(',')) {
                const specifier = raw.trim();
                if (!specifier || specifier.startsWith('type ')) continue;
                const [imported, alias] = specifier.split(/\s+as\s+/).map((part) => part.trim());
                if (!/^[A-Z]/.test(imported) || (imported.endsWith('Icon') && !alias)) {
                    barrel.push(specifier);
                    continue;
                }
                direct.push(`import ${alias ?? imported} from '${lucideIconPath(imported)}';`);
            }
            const fallback = barrel.length > 0 ? `import { ${barrel.join(', ')} } from 'lucide-react';` : '';
            return [...direct, fallback].filter(Boolean).join('\n') || statement;
        });
    },
};

export default defineConfig(({ isSsrBuild }) => ({
    build: { manifest: !isSsrBuild, reportCompressedSize: false },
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
    plugins: lazyPlugins(() => [
        lucideDirectIcons,
        laravel({
            input: ['resources/css/app.css', 'resources/js/app.tsx'],
            refresh: false,
            detectTls: false,
        }),
        inertia(),
        react(),
        tailwindcss(),
    ]),
    server: {
        host: 'localhost',
        watch: { ignored: ['**/storage/**'] },
    },
}));
