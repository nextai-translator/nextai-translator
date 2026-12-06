import './legacy-tauri-ipc'
import { createRoot } from 'react-dom/client'
import { App } from './App'
import { WebviewWindow } from '@tauri-apps/api/webviewWindow'
import { startDesktopWebDAV } from './webdav'

import '../common/i18n.js'
import '../common/arabic-font.css'
import { trackDocumentLanguage } from '../common/document-language'

trackDocumentLanguage()

const root = createRoot(document.getElementById('root')!)

if (WebviewWindow.getCurrent().label === 'translator') {
    void startDesktopWebDAV().catch(() => console.warn('Could not start scheduled WebDAV sync.'))
}

root.render(<App />)
