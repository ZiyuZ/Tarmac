/// <reference types="vite/client" />
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '@fontsource-variable/inter';
import '@fontsource-variable/noto-sans-sc';
import '@fontsource-variable/jetbrains-mono';
import App from './App.tsx';
import { SettingsProvider } from './hooks/useSystemSettings';
import { I18nProvider } from './i18n';
import { TooltipProvider } from './components/ui/tooltip';
import { FeedbackProvider } from './components/ui/feedback';
import { AppUpdate } from './components/AppUpdate';
import { registerWebApp } from './pwa';
import './index.css';

async function launch() {
  void registerWebApp();
  const styles = Array.from(document.querySelectorAll<HTMLLinkElement>('link[data-launch-style]'));
  await Promise.all(
    styles.map((link) => {
      if (link.sheet) return;
      return new Promise<void>((resolve, reject) => {
        link.addEventListener('load', () => resolve(), { once: true });
        link.addEventListener('error', reject, { once: true });
      });
    }),
  );
  for (const style of styles) style.removeAttribute('media');

  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <SettingsProvider>
        <I18nProvider>
          <TooltipProvider delayDuration={250}>
            <FeedbackProvider>
              <App />
              <AppUpdate />
            </FeedbackProvider>
          </TooltipProvider>
        </I18nProvider>
      </SettingsProvider>
    </StrictMode>,
  );
}

// A missing stylesheet must leave the independent retry screen usable.
if (!document.documentElement.hasAttribute('data-style-error')) {
  launch().catch((error) => {
    document.documentElement.setAttribute('data-launch-error', '');
    console.error('Could not start Tarmac', error);
  });
}
