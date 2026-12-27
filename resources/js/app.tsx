import '../css/app.css';
import { createInertiaApp } from '@inertiajs/react';
import { watchInstallPrompt } from './lib/install';
import { resolvePage } from './pages';

void createInertiaApp({
    serverHead: true,
    progress: {
        color: 'var(--color-emerald-400)',
    },
    resolve: resolvePage,
});

if (typeof window !== 'undefined') watchInstallPrompt();

if (import.meta.env.PROD && 'serviceWorker' in navigator) {
    window.addEventListener('load', () => {
        void navigator.serviceWorker.register('/sw.js');
    });
}
