import { useSyncExternalStore } from 'react';

// Chromium only: not in TypeScript's DOM types.
type InstallPrompt = Event & { prompt: () => Promise<unknown> };

/** `prompt`: the browser can install with one tap. `ios`: only the Share menu can. */
export type InstallMode = 'prompt' | 'ios' | null;

let deferred: InstallPrompt | null = null;
const listeners = new Set<() => void>();

function setDeferred(event: InstallPrompt | null) {
    deferred = event;
    listeners.forEach((notify) => notify());
}

/** Runs once at startup: the browser offers the prompt before the admin mounts, and only once per load. */
export function watchInstallPrompt() {
    window.addEventListener('beforeinstallprompt', (event) => {
        event.preventDefault();
        setDeferred(event as InstallPrompt);
    });
    window.addEventListener('appinstalled', () => setDeferred(null));
}

export function useInstallMode(): InstallMode {
    return useSyncExternalStore(subscribe, currentMode, () => null);
}

export function promptInstall() {
    const event = deferred;
    // A prompt works only once; the browser sends a new one if it can ask again.
    setDeferred(null);
    void event?.prompt();
}

function subscribe(notify: () => void) {
    listeners.add(notify);
    return () => listeners.delete(notify);
}

function currentMode(): InstallMode {
    if (window.matchMedia('(display-mode: standalone)').matches) return null;
    if (deferred) return 'prompt';
    return isIOS() ? 'ios' : null;
}

function isIOS() {
    // iPadOS reports itself as a Mac, but no Mac has a touch screen.
    return (
        /iPhone|iPad|iPod/.test(navigator.userAgent) ||
        (navigator.userAgent.includes('Macintosh') && navigator.maxTouchPoints > 1)
    );
}
