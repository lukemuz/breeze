import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import './index.css';
import Root from './Root';
import { followKeyboard } from './lib/device';
import { watchTheme } from './lib/theme';

followKeyboard();
watchTheme();

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <Root />
  </StrictMode>,
);
