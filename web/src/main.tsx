/// <reference types="vite/client" />
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import App from './App.tsx';
import { SettingsProvider } from './hooks/useSystemSettings';
import { I18nProvider } from './i18n';
import { TooltipProvider } from './components/ui/tooltip';
import { FeedbackProvider } from './components/ui/feedback';
import { registerWebApp } from './pwa';
import './index.css';

void registerWebApp();

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <SettingsProvider>
      <I18nProvider>
        <TooltipProvider delayDuration={250}>
          <FeedbackProvider>
            <App />
          </FeedbackProvider>
        </TooltipProvider>
      </I18nProvider>
    </SettingsProvider>
  </StrictMode>,
);
