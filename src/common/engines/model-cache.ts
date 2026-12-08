import * as utils from '../utils'
import { IModel, IModelCapabilities } from './interfaces'

export const MODEL_CACHE_TTL_MS = 12 * 60 * 60 * 1000
export const NEGATIVE_CACHE_TTL_MS = 5000

const EXTENSION_CACHE_KEY = 'model-catalog-cache:v1'
const USERSCRIPT_CACHE_KEY = '__nextai_model_catalog_cache_v1'
const DESKTOP_CACHE_REV_KEY = 'nextai-model-cache-rev'

export interface IModelCacheEntry {
    models: IModel[]
    updatedAt: number
}

interface IUserscriptGM {
    getValue?: (key: string, defaultValue?: unknown) => Promise<unknown> | unknown
    setValue?: (key: string, value: unknown) => Promise<void> | void
}

const memoryCache = new Map<string, IModelCacheEntry>()
const negativeCache = new Map<string, number>()
const inFlight = new Map<string, Promise<IModel[]>>()

let listenersInitialized = false
let windowStorageListener: ((event: StorageEvent) => void) | undefined

function fnv1aHash(input: string): string {
    let hash = 0x811c9dc5
    for (let i = 0; i < input.length; i += 1) {
        hash ^= input.charCodeAt(i)
        hash = Math.imul(hash, 0x01000193)
    }
    return (hash >>> 0).toString(16).padStart(8, '0')
}

export function normalizeFirstApiKey(apiKey: string | undefined): string {
    if (!apiKey) {
        return ''
    }
    return (
        apiKey
            .split(',')
            .map((part) => part.trim())
            .find(Boolean) ?? ''
    )
}

export function normalizeCacheApiUrl(apiUrl: string | undefined): string {
    return (apiUrl ?? '').trim().replace(/\/+$/, '').toLowerCase()
}

export function buildModelCacheKey(provider: string, apiUrl: string | undefined, apiKey: string | undefined): string {
    return `${provider}:${normalizeCacheApiUrl(apiUrl)}:${fnv1aHash(normalizeFirstApiKey(apiKey))}`
}

function isTauriEnv(): boolean {
    return typeof window !== 'undefined' && (window as unknown as Record<string, unknown>)['__TAURI__'] !== undefined
}

function isElectronEnv(): boolean {
    return typeof navigator !== 'undefined' && navigator.userAgent.includes('Electron')
}

function isDesktopEnv(): boolean {
    return isTauriEnv() || isElectronEnv()
}

function getUserscriptGM(): IUserscriptGM | undefined {
    const gm = (globalThis as unknown as { GM?: IUserscriptGM }).GM
    if (gm && typeof gm.getValue === 'function' && typeof gm.setValue === 'function') {
        return gm
    }
    return undefined
}

async function getExtensionLocalStorage() {
    if (isDesktopEnv() || getUserscriptGM()) {
        return undefined
    }
    if (typeof utils.getBrowser !== 'function') {
        return undefined
    }
    try {
        const browser = await utils.getBrowser()
        if (!browser?.storage?.local) {
            return undefined
        }
        return browser.storage
    } catch {
        return undefined
    }
}

function ensureInvalidationListeners(): void {
    if (listenersInitialized) {
        return
    }
    listenersInitialized = true

    if (isDesktopEnv()) {
        if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
            if (windowStorageListener) {
                window.removeEventListener('storage', windowStorageListener)
            }
            windowStorageListener = (event: StorageEvent) => {
                if (event.key === DESKTOP_CACHE_REV_KEY) {
                    clearModelCacheMemory()
                }
            }
            window.addEventListener('storage', windowStorageListener)
        }
        if (isTauriEnv()) {
            void import('@/tauri/bindings')
                .then(({ events }) => events?.configUpdatedEvent?.listen?.(() => clearModelCacheMemory()))
                .catch(() => undefined)
        }
        return
    }

    if (getUserscriptGM()) {
        return
    }

    void getExtensionLocalStorage()
        .then((storage) => {
            storage?.onChanged?.addListener((changes, areaName) => {
                if (areaName === 'local' && changes[EXTENSION_CACHE_KEY]) {
                    clearModelCacheMemory()
                    const nextMap = changes[EXTENSION_CACHE_KEY].newValue
                    if (nextMap && typeof nextMap === 'object') {
                        for (const [entryKey, entry] of Object.entries(nextMap as Record<string, unknown>)) {
                            if (isValidCacheEntry(entry) && Date.now() - entry.updatedAt < MODEL_CACHE_TTL_MS) {
                                memoryCache.set(entryKey, entry)
                            }
                        }
                    }
                }
            })
        })
        .catch(() => undefined)
}

function isValidCacheEntry(value: unknown): value is IModelCacheEntry {
    if (!value || typeof value !== 'object') {
        return false
    }
    const candidate = value as Partial<IModelCacheEntry>
    return Array.isArray(candidate.models) && typeof candidate.updatedAt === 'number'
}

async function readPersistedEntry(key: string): Promise<IModelCacheEntry | undefined> {
    try {
        if (isDesktopEnv()) {
            const { getLocalDB } = await import('../internal-services/db')
            const record = await getLocalDB().modelCache.get(key)
            if (record && isValidCacheEntry(record)) {
                return { models: record.models, updatedAt: record.updatedAt }
            }
            return undefined
        }

        const gm = getUserscriptGM()
        if (gm?.getValue) {
            const raw = await gm.getValue(USERSCRIPT_CACHE_KEY, undefined)
            const map = typeof raw === 'string' ? JSON.parse(raw) : raw
            const entry = map && typeof map === 'object' ? (map as Record<string, unknown>)[key] : undefined
            return isValidCacheEntry(entry) ? entry : undefined
        }

        const storage = await getExtensionLocalStorage()
        if (storage?.local) {
            const items = await storage.local.get([EXTENSION_CACHE_KEY])
            const map = items?.[EXTENSION_CACHE_KEY]
            const entry = map && typeof map === 'object' ? (map as Record<string, unknown>)[key] : undefined
            return isValidCacheEntry(entry) ? entry : undefined
        }
    } catch {
        // Best-effort persistent cache; never block requests on storage failures.
    }
    return undefined
}

async function writePersistedEntry(key: string, entry: IModelCacheEntry): Promise<void> {
    try {
        if (isDesktopEnv()) {
            const { getLocalDB } = await import('../internal-services/db')
            await getLocalDB().modelCache.put({
                key,
                models: entry.models,
                updatedAt: entry.updatedAt,
            })
            try {
                window.localStorage?.setItem(DESKTOP_CACHE_REV_KEY, String(Date.now()))
            } catch {
                // Ignore restricted/private storage errors.
            }
            return
        }

        const gm = getUserscriptGM()
        if (gm?.getValue && gm.setValue) {
            const raw = await gm.getValue(USERSCRIPT_CACHE_KEY, undefined)
            const parsed = typeof raw === 'string' ? JSON.parse(raw) : raw
            const nextMap: Record<string, IModelCacheEntry> =
                parsed && typeof parsed === 'object' ? { ...(parsed as Record<string, IModelCacheEntry>) } : {}
            nextMap[key] = entry
            await gm.setValue(USERSCRIPT_CACHE_KEY, JSON.stringify(nextMap))
            return
        }

        const storage = await getExtensionLocalStorage()
        if (storage?.local) {
            const items = await storage.local.get([EXTENSION_CACHE_KEY])
            const current = items?.[EXTENSION_CACHE_KEY]
            const nextMap: Record<string, IModelCacheEntry> =
                current && typeof current === 'object' ? { ...(current as Record<string, IModelCacheEntry>) } : {}
            nextMap[key] = entry
            await storage.local.set({ [EXTENSION_CACHE_KEY]: nextMap })
        }
    } catch {
        // Best-effort persistent cache; memory cache still holds the fresh list.
    }
}

export interface IGetOrFetchModelsParams {
    provider: string
    apiUrl?: string
    apiKey?: string
    forceRefresh?: boolean
    ttlMs?: number
    fetcher: () => Promise<IModel[]>
}

export async function getOrFetchModels({
    provider,
    apiUrl,
    apiKey,
    forceRefresh = false,
    ttlMs = MODEL_CACHE_TTL_MS,
    fetcher,
}: IGetOrFetchModelsParams): Promise<IModel[]> {
    ensureInvalidationListeners()
    const key = buildModelCacheKey(provider, apiUrl, apiKey)
    const now = Date.now()

    if (!forceRefresh) {
        const mem = memoryCache.get(key)
        if (mem && now - mem.updatedAt < ttlMs) {
            return mem.models
        }

        const existing = inFlight.get(key)
        if (existing) {
            return existing
        }

        const persisted = await readPersistedEntry(key)
        if (persisted && Date.now() - persisted.updatedAt < ttlMs) {
            const current = memoryCache.get(key)
            if (current && current.updatedAt >= persisted.updatedAt) {
                return current.models
            }
            memoryCache.set(key, persisted)
            negativeCache.delete(key)
            return persisted.models
        }

        // Re-check inFlight in case another caller started fetching while we awaited storage.
        const concurrent = inFlight.get(key)
        if (concurrent) {
            return concurrent
        }
    }

    const holder: { promise?: Promise<IModel[]> } = {}
    const promise = (async () => {
        const models = await fetcher()
        if (inFlight.get(key) === holder.promise) {
            const entry: IModelCacheEntry = { models, updatedAt: Date.now() }
            memoryCache.set(key, entry)
            negativeCache.delete(key)
            await writePersistedEntry(key, entry)
        }
        return models
    })()
    holder.promise = promise

    inFlight.set(key, promise)
    try {
        return await promise
    } finally {
        if (inFlight.get(key) === promise) {
            inFlight.delete(key)
        }
    }
}

export function getCachedModelCapabilitiesSync(
    provider: string,
    apiUrl: string | undefined,
    apiKey: string | undefined,
    modelId: string
): IModelCapabilities | undefined {
    const key = buildModelCacheKey(provider, apiUrl, apiKey)
    const mem = memoryCache.get(key)
    if (!mem || Date.now() - mem.updatedAt >= MODEL_CACHE_TTL_MS) {
        return undefined
    }
    return mem.models.find((model) => model.id === modelId)?.capabilities
}

export async function getCachedModelCapabilities(
    provider: string,
    apiUrl: string | undefined,
    apiKey: string | undefined,
    modelId: string
): Promise<IModelCapabilities | undefined> {
    ensureInvalidationListeners()
    const key = buildModelCacheKey(provider, apiUrl, apiKey)
    const mem = memoryCache.get(key)
    if (mem) {
        if (Date.now() - mem.updatedAt < MODEL_CACHE_TTL_MS) {
            return mem.models.find((model) => model.id === modelId)?.capabilities
        }
        memoryCache.delete(key)
    }

    const missedAt = negativeCache.get(key)
    if (missedAt !== undefined && Date.now() - missedAt < NEGATIVE_CACHE_TTL_MS) {
        return undefined
    }

    const persisted = await readPersistedEntry(key)
    if (persisted && Date.now() - persisted.updatedAt < MODEL_CACHE_TTL_MS) {
        const current = memoryCache.get(key)
        if (current && current.updatedAt >= persisted.updatedAt) {
            return current.models.find((model) => model.id === modelId)?.capabilities
        }
        memoryCache.set(key, persisted)
        negativeCache.delete(key)
        return persisted.models.find((model) => model.id === modelId)?.capabilities
    }

    negativeCache.set(key, Date.now())
    return undefined
}

export function clearModelCacheMemory(): void {
    memoryCache.clear()
    negativeCache.clear()
}

export function resetModelCacheForTests(): void {
    if (windowStorageListener && typeof window !== 'undefined' && typeof window.removeEventListener === 'function') {
        window.removeEventListener('storage', windowStorageListener)
        windowStorageListener = undefined
    }
    memoryCache.clear()
    negativeCache.clear()
    inFlight.clear()
    listenersInitialized = false
}
