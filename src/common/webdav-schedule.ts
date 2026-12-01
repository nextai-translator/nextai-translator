import { actionInternalService } from './internal-services/action'
import { getLocalDB } from './internal-services/db'
import type { IBrowser } from './types'
import { getActionSettings } from './webdav-action-settings'
import {
    type ConflictResolution,
    type SettingsChanges,
    type SyncBaseline,
    type WebDAVConnection,
    SyncConflict,
    SyncError,
    isSyncBaseline,
    synchronizeSettings,
    validateWebDAVConnection,
    webdavSettingKeys,
} from './webdav-sync'

export const WEBDAV_INTERVALS = [3, 15, 30, 60] as const
export type WebDAVInterval = (typeof WEBDAV_INTERVALS)[number]
export const WEBDAV_STATE_KEY = 'nextai-translator.webdav'
export const WEBDAV_ALARM = 'webdav-settings-sync'
export const WEBDAV_DESKTOP_TICK = 'webdav-sync-tick'

export interface WebDAVSyncState {
    url: string
    username: string
    baseline?: SyncBaseline
    schedule?: {
        interval: WebDAVInterval
        password: string
        passphrase: string
        nextRunAt: number
    }
    lastSuccess?: number
    failure?: { code: string; status?: number }
}

interface Platform {
    storage: IBrowser['storage']['sync']
    fetch: typeof globalThis.fetch
    checkPermission?: (origin: string) => Promise<boolean>
    invalidateSettings?: () => void
    notifySettingsChanged?: () => Promise<void>
}

// IndexedDB is shared by the settings window and its background runner and is local to the device.
export const getWebDAVState = () => getLocalDB().webdav.get(WEBDAV_STATE_KEY)
export const saveWebDAVState = (state: WebDAVSyncState) => getLocalDB().webdav.put(state, WEBDAV_STATE_KEY)
export const webdavOrigin = (url: URL) => `${url.protocol}//${url.hostname}/*`
export const nextWebDAVRun = (interval: WebDAVInterval) => Date.now() + interval * 60_000

export function withWebDAVLock<T>(run: () => Promise<T>): Promise<T> {
    return navigator.locks ? navigator.locks.request(WEBDAV_STATE_KEY, () => run()) : run()
}

export function readLegacyWebDAVState(): WebDAVSyncState | undefined {
    try {
        const saved = JSON.parse(localStorage.getItem(WEBDAV_STATE_KEY) ?? 'null')
        if (typeof saved?.url === 'string' && typeof saved.username === 'string') {
            return {
                url: saved.url,
                username: saved.username,
                baseline: isSyncBaseline(saved.baseline) ? saved.baseline : undefined,
            }
        }
    } catch {
        // Malformed data from an older version has no usable baseline.
    }
}

export async function applyWebDAVChanges(storage: Platform['storage'], { actionChanges, ...changes }: SettingsChanges) {
    if (actionChanges) {
        const mode = await actionInternalService.applySyncedActions(actionChanges)
        if (mode !== undefined) changes.defaultTranslateMode = mode
    }
    if (Object.keys(changes).length) await storage.set(changes)
}

export async function syncWebDAV(
    platform: Platform,
    connection: WebDAVConnection,
    saved?: WebDAVSyncState,
    resolution?: ConflictResolution,
    writeLocal?: (changes: SettingsChanges) => Promise<void>
): Promise<SyncBaseline> {
    const url = validateWebDAVConnection(connection)
    if (platform.checkPermission && !(await platform.checkPermission(webdavOrigin(url)))) {
        throw new SyncError('permission')
    }
    return synchronizeSettings({
        connection,
        baseline: saved?.url === url.href && saved.username === connection.username ? saved.baseline : undefined,
        resolution,
        fetch: (address, init) => platform.fetch(address, init),
        readLocal: async () => {
            platform.invalidateSettings?.()
            const { defaultTranslateMode, ...settings } = await platform.storage.get([
                ...webdavSettingKeys,
                'defaultTranslateMode',
            ])
            return {
                ...settings,
                actionSettings: getActionSettings(await actionInternalService.list(), defaultTranslateMode),
            }
        },
        writeLocal:
            writeLocal ??
            (async (changes) => {
                platform.invalidateSettings?.()
                await applyWebDAVChanges(platform.storage, changes)
                await platform.notifySettingsChanged?.()
            }),
    })
}

export async function runScheduledWebDAV(platform: Platform, checkDeadline = false): Promise<void> {
    await navigator.locks?.request(WEBDAV_STATE_KEY, { ifAvailable: true }, async (lock) => {
        if (!lock) return
        const saved = await getWebDAVState()
        if (!saved?.schedule || (checkDeadline && saved.schedule.nextRunAt > Date.now())) return
        const { interval, password, passphrase } = saved.schedule
        const schedule = { interval, password, passphrase, nextRunAt: nextWebDAVRun(interval) }
        const connection = { url: saved.url, username: saved.username, password, passphrase }
        let result: WebDAVSyncState
        try {
            const baseline = await syncWebDAV(platform, connection, saved)
            result = { ...saved, schedule, baseline, lastSuccess: Date.now(), failure: undefined }
        } catch (error) {
            const failure =
                error instanceof SyncConflict
                    ? { code: 'conflict' }
                    : error instanceof SyncError
                    ? { code: error.code, status: error.status }
                    : { code: 'storage' }
            result = { ...saved, schedule, failure }
        }
        await saveWebDAVState(result)
    })
}
