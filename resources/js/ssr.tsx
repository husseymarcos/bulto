import '../css/app.css';
import { createInertiaApp } from '@inertiajs/react';
import createServer from '@inertiajs/react/server';
import { renderToString } from 'react-dom/server';
import { resolvePage } from './pages';

const renderPromise = createInertiaApp({
    serverHead: true,
    progress: {
        color: 'var(--color-emerald-400)',
    },
    resolve: resolvePage,
});

renderPromise.catch((error) => console.error(error));

type Render = Exclude<Awaited<typeof renderPromise>, void>;

const renderPage = async (page: Parameters<Render>[0]) => {
    const render = await renderPromise;
    if (!render) {
        throw new Error('Inertia SSR renderer was not created');
    }
    return render(page, renderToString);
};

if (import.meta.env.PROD) {
    createServer(renderPage);
}

export default renderPage;
