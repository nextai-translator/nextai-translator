import * as utils from '../utils'
import { IModel, IModelCapabilities } from './interfaces'
import {
    deriveClaudeCapabilitiesFromFacts,
    deriveGeminiCapabilitiesFromFacts,
    IRawCachedClaudeCapabilities,
    IRawCachedGeminiCapabilities,
    normalizeModelId,
} from './model-capabilities'

export type CachedCapabilityProvider = 'Claude' | 'Gemini'

export type RawCachedCapabilitiesMap<P extends CachedCapabilityProvider = CachedCapabilityProvider> = P extends 'Claude'
    ? Record<string, IRawCachedClaudeCapabilities>
    : P extends 'Gemini'
    ? Record<string, IRawCachedGeminiCapabilities>
    : never

type RawCapabilityFact = IRawCachedClaudeCapabilities | IRawCachedGeminiCapabilities

interface ICapabilityCacheSlot {
    cacheKey: string
    capabilities: Record<string, RawCapabilityFact>
}

interface IUserscriptGM {
    getValue?: (key: string, defaultValue?: unknown) => Promise<unknown> | unknown
    setValue?: (key: string, value: unknown) => Promise<void> | void
}

const PROVIDERS: readonly CachedCapabilityProvider[] = ['Claude', 'Gemini']

// `undefined` (absent from Map) = not loaded from persistence yet; `null` = confirmed empty on disk.
const memorySlots = new Map<CachedCapabilityProvider, ICapabilityCacheSlot | null>()
const invalidationEpoch = new Map<CachedCapabilityProvider, number>()
const inFlight = new Map<string, Promise<IModel[]>>()

let listenersInitialized = false
let listenerGeneration = 0
let windowStorageListener: ((event: StorageEvent) => void) | undefined
let tauriUnlistenConfigUpdated: (() => void) | undefined
let extensionStorageListener: ((changes: Record<string, { newValue?: unknown }>, areaName: string) => void) | undefined
let extensionStorageRef:
    | {
          onChanged?: {
              removeListener?: (
                  listener: (changes: Record<string, { newValue?: unknown }>, areaName: string) => void
              ) => void
          }
      }
    | undefined

function isCachedCapabilityProvider(provider: string): provider is CachedCapabilityProvider {
    return provider === 'Claude' || provider === 'Gemini'
}

export function getDesktopCapabilityCacheKey(provider: CachedCapabilityProvider): string {
    return `nextai-model-capability-cache:${provider}`
}

export function getExtensionCapabilityCacheKey(provider: CachedCapabilityProvider): string {
    return `model-capability-cache:${provider}`
}

export function getUserscriptCapabilityCacheKey(provider: CachedCapabilityProvider): string {
    return `__nextai_model_capability_cache_${provider}`
}

function getEpoch(provider: CachedCapabilityProvider): number {
    return invalidationEpoch.get(provider) ?? 0
}

function bumpEpoch(provider: CachedCapabilityProvider): number {
    const next = getEpoch(provider) + 1
    invalidationEpoch.set(provider, next)
    return next
}

function bumpAllEpochs(): void {
    for (const provider of PROVIDERS) {
        bumpEpoch(provider)
    }
}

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
    const gm =
        typeof GM !== 'undefined'
            ? (GM as unknown as IUserscriptGM)
            : (globalThis as unknown as { GM?: IUserscriptGM }).GM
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

function isPlainObject(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === 'object' && !Array.isArray(value)
}

function isValidCapabilitySlot(value: unknown): value is ICapabilityCacheSlot {
    if (!isPlainObject(value)) {
        return false
    }
    return typeof value.cacheKey === 'string' && value.cacheKey.length > 0 && isPlainObject(value.capabilities)
}

function parseSlotJson(raw: unknown): ICapabilityCacheSlot | undefined {
    if (raw === undefined || raw === null) {
        return undefined
    }
    try {
        const parsed = typeof raw === 'string' ? JSON.parse(raw) : raw
        return isValidCapabilitySlot(parsed) ? parsed : undefined
    } catch {
        return undefined
    }
}

function providerForDesktopKey(key: string): CachedCapabilityProvider | undefined {
    for (const provider of PROVIDERS) {
        if (getDesktopCapabilityCacheKey(provider) === key) {
            return provider
        }
    }
    return undefined
}

function providerForExtensionKey(key: string): CachedCapabilityProvider | undefined {
    for (const provider of PROVIDERS) {
        if (getExtensionCapabilityCacheKey(provider) === key) {
            return provider
        }
    }
    return undefined
}

function ensureInvalidationListeners(): void {
    if (listenersInitialized) {
        return
    }
    listenersInitialized = true
    const generation = listenerGeneration

    if (isDesktopEnv()) {
        if (typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
            if (windowStorageListener) {
                window.removeEventListener('storage', windowStorageListener)
            }
            windowStorageListener = (event: StorageEvent) => {
                try {
                    if (event.storageArea && event.storageArea !== window.localStorage) {
                        return
                    }
                } catch {
                    return
                }
                if (event.key === null) {
                    clearModelCacheMemory()
                    return
                }
                const provider = providerForDesktopKey(event.key)
                if (!provider) {
                    return
                }
                bumpEpoch(provider)
                if (event.newValue === null) {
                    memorySlots.set(provider, null)
                    return
                }
                memorySlots.set(provider, parseSlotJson(event.newValue) ?? null)
            }
            window.addEventListener('storage', windowStorageListener)
        }
        if (isTauriEnv()) {
            void import('@/tauri/bindings')
                .then(({ events }) => events?.configUpdatedEvent?.listen?.(() => clearModelCacheMemory()))
                .then((unlisten) => {
                    if (typeof unlisten !== 'function') {
                        return
                    }
                    if (generation !== listenerGeneration) {
                        unlisten()
                        return
                    }
                    tauriUnlistenConfigUpdated = unlisten
                })
                .catch(() => undefined)
        }
        return
    }

    if (getUserscriptGM()) {
        return
    }

    void getExtensionLocalStorage()
        .then((storage) => {
            if (generation !== listenerGeneration || !storage?.onChanged?.addListener) {
                return
            }
            const listener = (changes: Record<string, { newValue?: unknown }>, areaName: string) => {
                if (areaName !== 'local') {
                    return
                }
                for (const [changedKey, change] of Object.entries(changes)) {
                    const provider = providerForExtensionKey(changedKey)
                    if (!provider) {
                        continue
                    }
                    bumpEpoch(provider)
                    memorySlots.set(provider, parseSlotJson(change?.newValue) ?? null)
                }
            }
            extensionStorageListener = listener
            extensionStorageRef = storage as typeof extensionStorageRef
            storage.onChanged.addListener(listener)
        })
        .catch(() => undefined)
}

function readDesktopSlotSync(provider: CachedCapabilityProvider): ICapabilityCacheSlot | null | undefined {
    try {
        if (typeof window === 'undefined' || !window.localStorage) {
            return undefined
        }
        const raw = window.localStorage.getItem(getDesktopCapabilityCacheKey(provider))
        if (raw === null) {
            return null
        }
        return parseSlotJson(raw) ?? null
    } catch {
        return undefined
    }
}

async function readPersistedSlot(provider: CachedCapabilityProvider): Promise<ICapabilityCacheSlot | null> {
    try {
        if (isDesktopEnv()) {
            return readDesktopSlotSync(provider) ?? null
        }

        const gm = getUserscriptGM()
        if (gm?.getValue) {
            const raw = await gm.getValue(getUserscriptCapabilityCacheKey(provider), undefined)
            return parseSlotJson(raw) ?? null
        }

        const storage = await getExtensionLocalStorage()
        if (storage?.local) {
            const key = getExtensionCapabilityCacheKey(provider)
            const items = await storage.local.get([key])
            return parseSlotJson(items?.[key]) ?? null
        }
    } catch {
        // Best-effort persistent cache; never block requests on storage failures.
    }
    return null
}

async function writePersistedSlot(
    provider: CachedCapabilityProvider,
    slot: ICapabilityCacheSlot,
    writeEpoch: number
): Promise<void> {
    try {
        if (isDesktopEnv()) {
            if (typeof window !== 'undefined' && window.localStorage) {
                window.localStorage.setItem(getDesktopCapabilityCacheKey(provider), JSON.stringify(slot))
            }
            return
        }

        const gm = getUserscriptGM()
        if (gm?.setValue) {
            if (getEpoch(provider) === writeEpoch) {
                await gm.setValue(getUserscriptCapabilityCacheKey(provider), JSON.stringify(slot))
            }
            return
        }

        const storage = await getExtensionLocalStorage()
        if (storage?.local && getEpoch(provider) === writeEpoch) {
            await storage.local.set({ [getExtensionCapabilityCacheKey(provider)]: slot })
        }
    } catch {
        // Best-effort persistent cache; memory slot still holds the fresh capabilities.
    }
}

function deriveFromSlot(
    provider: CachedCapabilityProvider,
    slot: ICapabilityCacheSlot | null | undefined,
    expectedKey: string,
    modelId: string
): IModelCapabilities | undefined {
    if (!slot || slot.cacheKey !== expectedKey) {
        return undefined
    }
    const lookupId = provider === 'Gemini' ? normalizeModelId(modelId) : modelId
    if (!lookupId) {
        return undefined
    }
    if (!Object.prototype.hasOwnProperty.call(slot.capabilities, lookupId)) {
        return undefined
    }
    const rawFacts = slot.capabilities[lookupId]
    if (provider === 'Claude') {
        return deriveClaudeCapabilitiesFromFacts(lookupId, rawFacts as IRawCachedClaudeCapabilities)
    }
    return deriveGeminiCapabilitiesFromFacts(lookupId, rawFacts as IRawCachedGeminiCapabilities)
}

export async function dedupeInFlightModels(cacheKey: string, fetcher: () => Promise<IModel[]>): Promise<IModel[]> {
    const existing = inFlight.get(cacheKey)
    if (existing) {
        return existing
    }

    const promise = (async () => fetcher())()
    inFlight.set(cacheKey, promise)
    try {
        return await promise
    } finally {
        if (inFlight.get(cacheKey) === promise) {
            inFlight.delete(cacheKey)
        }
    }
}

export async function saveModelCapabilities<P extends CachedCapabilityProvider>(
    provider: P,
    apiUrl: string | undefined,
    apiKey: string | undefined,
    capabilities: RawCachedCapabilitiesMap<P>
): Promise<void> {
    ensureInvalidationListeners()
    const cacheKey = buildModelCacheKey(provider, apiUrl, apiKey)
    const slot: ICapabilityCacheSlot = {
        cacheKey,
        capabilities: { ...capabilities },
    }
    const writeEpoch = bumpEpoch(provider)
    memorySlots.set(provider, slot)
    await writePersistedSlot(provider, slot, writeEpoch)
}

export function getCachedModelCapabilitiesSync(
    provider: CachedCapabilityProvider,
    apiUrl: string | undefined,
    apiKey: string | undefined,
    modelId: string
): IModelCapabilities | undefined {
    if (!isCachedCapabilityProvider(provider)) {
        return undefined
    }
    ensureInvalidationListeners()
    if (!memorySlots.has(provider) && isDesktopEnv()) {
        const persisted = readDesktopSlotSync(provider)
        if (persisted !== undefined) {
            memorySlots.set(provider, persisted)
        }
    }
    const slot = memorySlots.get(provider)
    const expectedKey = buildModelCacheKey(provider, apiUrl, apiKey)
    return deriveFromSlot(provider, slot, expectedKey, modelId)
}

export async function getCachedModelCapabilities(
    provider: CachedCapabilityProvider,
    apiUrl: string | undefined,
    apiKey: string | undefined,
    modelId: string
): Promise<IModelCapabilities | undefined> {
    if (!isCachedCapabilityProvider(provider)) {
        return undefined
    }
    ensureInvalidationListeners()
    const expectedKey = buildModelCacheKey(provider, apiUrl, apiKey)

    if (memorySlots.has(provider)) {
        return deriveFromSlot(provider, memorySlots.get(provider), expectedKey, modelId)
    }

    const epoch = getEpoch(provider)
    const persisted = await readPersistedSlot(provider)
    if (getEpoch(provider) === epoch) {
        memorySlots.set(provider, persisted)
        return deriveFromSlot(provider, persisted, expectedKey, modelId)
    }
    return deriveFromSlot(provider, memorySlots.get(provider), expectedKey, modelId)
}

export function clearModelCacheMemory(): void {
    bumpAllEpochs()
    memorySlots.clear()
}

export function resetModelCacheForTests(): void {
    listenerGeneration += 1
    if (windowStorageListener && typeof window !== 'undefined' && typeof window.removeEventListener === 'function') {
        window.removeEventListener('storage', windowStorageListener)
        windowStorageListener = undefined
    }
    if (tauriUnlistenConfigUpdated) {
        try {
            tauriUnlistenConfigUpdated()
        } catch {
            // Ignore teardown errors in tests.
        }
        tauriUnlistenConfigUpdated = undefined
    }
    if (extensionStorageListener && extensionStorageRef?.onChanged?.removeListener) {
        try {
            extensionStorageRef.onChanged.removeListener(extensionStorageListener)
        } catch {
            // Ignore teardown errors in tests.
        }
    }
    extensionStorageListener = undefined
    extensionStorageRef = undefined
    bumpAllEpochs()
    memorySlots.clear()
    inFlight.clear()
    listenersInitialized = false
}
