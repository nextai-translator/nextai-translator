import { getCurrentWebviewWindow } from '@tauri-apps/api/webviewWindow'
import { fetch } from '@tauri-apps/plugin-http'
import { invalidateTauriSettingsCache, tauriBrowser } from '../common/polyfills/tauri'
import { runScheduledWebDAV, WEBDAV_DESKTOP_TICK } from '../common/webdav-schedule'
import { events } from './bindings'

export const desktopWebDAV = {
    storage: tauriBrowser.storage.sync,
    fetch: (address: RequestInfo | URL, options?: RequestInit) => fetch(address, { ...options, maxRedirections: 0 }),
    invalidateSettings: invalidateTauriSettingsCache,
    notifySettingsChanged: () => events.configUpdatedEvent.emit(),
}

export function startDesktopWebDAV() {
    const tick = () => {
        void runScheduledWebDAV(desktopWebDAV, true).catch(() =>
            console.warn('Could not store the WebDAV sync result.')
        )
    }
    return getCurrentWebviewWindow()
        .listen(WEBDAV_DESKTOP_TICK, tick)
        .then(() => tick())
}
