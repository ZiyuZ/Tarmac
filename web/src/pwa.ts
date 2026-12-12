interface InstallPrompt extends Event {
  prompt(): Promise<void>;
}

const standalone = window.matchMedia('(display-mode: standalone)');
const changes = new EventTarget();
let pending: InstallPrompt | null = null;
let installed = false;

function notify() {
  changes.dispatchEvent(new Event('change'));
}

export async function registerWebApp() {
  // The browser can offer installation before the lazy Settings view mounts.
  window.addEventListener('beforeinstallprompt', (event) => {
    event.preventDefault();
    pending = event as InstallPrompt;
    notify();
  });
  window.addEventListener('appinstalled', () => {
    installed = true;
    pending = null;
    notify();
  });

  if (import.meta.env.PROD && window.isSecureContext && 'serviceWorker' in navigator) {
    try {
      await navigator.serviceWorker.register('/sw.js', { updateViaCache: 'none' });
    } catch (error) {
      // A restricted browser can still use the live dashboard.
      console.warn('Tarmac service worker unavailable', error);
    }
  }
}

export function subscribeInstall(onChange: () => void) {
  changes.addEventListener('change', onChange);
  standalone.addEventListener('change', onChange);
  return () => {
    changes.removeEventListener('change', onChange);
    standalone.removeEventListener('change', onChange);
  };
}

export function installState() {
  const iosStandalone = 'standalone' in navigator ? navigator.standalone : undefined;
  if (installed || standalone.matches || iosStandalone) return 'installed';
  if (!window.isSecureContext) return 'insecure';
  if (pending) return 'prompt';
  return iosStandalone === false ? 'ios' : 'browser';
}

export async function installWebApp() {
  // This browser event is single-use, including when the user cancels.
  const event = pending;
  pending = null;
  notify();
  await event?.prompt();
}
