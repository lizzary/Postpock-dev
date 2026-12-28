import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import './ui/styles/tokens.css';
import './ui/styles/base.css';
import { initialize } from './bridge/index.js';
import { App } from './app/App.jsx';
import { watchKeyboard } from './ui/lib/keyboard.js';

watchKeyboard();
initialize();

createRoot(document.getElementById('root')).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
