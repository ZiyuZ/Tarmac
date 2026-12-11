import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import '@fontsource-variable/inter';
import '@fontsource-variable/noto-sans-sc';
import '@fontsource-variable/jetbrains-mono';
import App from './App.tsx';
import { I18nProvider } from './i18n';
import { TooltipProvider } from './components/ui/tooltip';
import { FeedbackProvider } from './components/ui/feedback';
import './index.css';

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <I18nProvider>
      <TooltipProvider delayDuration={250}>
        <FeedbackProvider>
          <App />
        </FeedbackProvider>
      </TooltipProvider>
    </I18nProvider>
  </StrictMode>,
);
