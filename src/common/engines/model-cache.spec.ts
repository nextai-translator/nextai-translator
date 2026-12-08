import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { IModel } from './interfaces'
import {
    buildModelCacheKey,
    clearModelCacheMemory,
    dedupeInFlightModels,
    getCachedModelCapabilities,
    getCachedModelCapabilitiesSync,
    getDesktopCapabilityCacheKey,
    getExtensionCapabilityCacheKey,
    getUserscriptCapabilityCacheKey,
    resetModelCacheForTests,
    saveModelCapabilities,
} from './model-cache'
import type { IRawCachedClaudeCapabilities } from './model-capabilities'
import * as utils from '../utils'

vi.mock('../utils', () => ({
    getBrowser: vi.fn(),
}))

const SAMPLE_MODELS: IModel[] = [
    {
        id: 'claude-opus-6-0',
        name: 'Claude Opus 6',
    },
]

const SAMPLE_CLAUDE_FACTS: Record<string, IRawCachedClaudeCapabilities> = {
    'claude-opus-6-0': {
        maxOutputTokens: 48000,
        thinking: {
            supported: true,
            types: { adaptive: true, disabled: false },
        },
        effort: {
            supported: true,
            levels: ['low', 'high', 'ultra'],
        },
    },
}

describe('model-cache', () => {
    beforeEach(() => {
        resetModelCacheForTests()
        vi.mocked(utils.getBrowser).mockReset()
        delete (window as unknown as Record<string, unknown>)['__TAURI__']
        delete (globalThis as unknown as Record<string, unknown>)['GM']
        window.localStorage.clear()
    })

    afterEach(() => {
        resetModelCacheForTests()
        delete (window as unknown as Record<string, unknown>)['__TAURI__']
        delete (globalThis as unknown as Record<string, unknown>)['GM']
        window.localStorage.clear()
        vi.restoreAllMocks()
    })

    it('builds normalized hashed cache keys without leaking raw API keys', () => {
        const keyA = buildModelCacheKey('Claude', 'https://api.anthropic.com/', '  sk-ant-secret-1 , sk-ant-secret-2 ')
        const keyB = buildModelCacheKey('Claude', 'HTTPS://API.ANTHROPIC.COM', 'sk-ant-secret-1')
        expect(keyA).toBe(keyB)
        expect(keyA).not.toContain('sk-ant-secret-1')
        expect(keyA).toMatch(/^Claude:https:\/\/api\.anthropic\.com:[0-9a-f]{8}$/)
    })

    it('deduplicates concurrent in-flight fetches, re-fetches sequentially, and cleans up errors', async () => {
        let resolveFetch: ((models: IModel[]) => void) | undefined
        const fetcher = vi.fn(
            () =>
                new Promise<IModel[]>((resolve) => {
                    resolveFetch = resolve
                })
        )
        const key = buildModelCacheKey('Claude', 'https://api.anthropic.com', 'sk-test')

        const p1 = dedupeInFlightModels(key, fetcher)
        const p2 = dedupeInFlightModels(key, fetcher)
        resolveFetch?.(SAMPLE_MODELS)
        expect(await p1).toEqual(SAMPLE_MODELS)
        expect(await p2).toEqual(SAMPLE_MODELS)
        expect(fetcher).toHaveBeenCalledTimes(1)

        // Sequential call always fetches fresh models (no model-list cache).
        fetcher.mockResolvedValueOnce([...SAMPLE_MODELS, { id: 'claude-sonnet-6-0', name: 'Claude Sonnet 6' }])
        const second = await dedupeInFlightModels(key, fetcher)
        expect(second).toHaveLength(2)
        expect(fetcher).toHaveBeenCalledTimes(2)

        // Errors are never cached and clear inFlight immediately.
        fetcher.mockRejectedValueOnce(new Error('Invalid API key')).mockResolvedValueOnce(SAMPLE_MODELS)
        await expect(dedupeInFlightModels(key, fetcher)).rejects.toThrow('Invalid API key')
        await expect(dedupeInFlightModels(key, fetcher)).resolves.toEqual(SAMPLE_MODELS)
        expect(fetcher).toHaveBeenCalledTimes(4)
    })

    it('stores minimal raw facts in a single slot per provider, derives dynamically, and overwrites on key/URL switch', async () => {
        const localStore: Record<string, unknown> = {}
        const localGet = vi.fn(async (keys: string[]) => Object.fromEntries(keys.map((key) => [key, localStore[key]])))
        const localSet = vi.fn(async (items: Record<string, unknown>) => {
            Object.assign(localStore, items)
        })
        vi.mocked(utils.getBrowser).mockResolvedValue({
            storage: {
                local: { get: localGet, set: localSet },
                sync: { get: vi.fn(), set: vi.fn() },
            },
        } as never)

        await saveModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-key-1', SAMPLE_CLAUDE_FACTS)

        const claudeStorageKey = getExtensionCapabilityCacheKey('Claude')
        expect(Object.keys(localStore)).toEqual([claudeStorageKey])
        const storedSlot = localStore[claudeStorageKey] as Record<string, unknown>
        expect(storedSlot).toEqual({
            cacheKey: buildModelCacheKey('Claude', 'https://api.anthropic.com', 'sk-key-1'),
            capabilities: SAMPLE_CLAUDE_FACTS,
        })
        expect(storedSlot).not.toHaveProperty('updatedAt')
        expect(storedSlot).not.toHaveProperty('models')
        expect(
            (storedSlot.capabilities as Record<string, Record<string, unknown>>)['claude-opus-6-0']
        ).not.toHaveProperty('mode')
        expect(
            (storedSlot.capabilities as Record<string, Record<string, unknown>>)['claude-opus-6-0']
        ).not.toHaveProperty('canDisable')

        // Dynamic derivation produces full thinking spec and maxOutputTokens.
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-key-1', 'claude-opus-6-0')
        ).toEqual({
            maxOutputTokens: 48000,
            thinking: {
                supported: true,
                mode: 'adaptive',
                canDisable: false,
                offLevel: 'low',
                levels: ['low', 'high', 'ultra'],
                defaultLevel: 'high',
            },
        })

        // Prototype keys never collide with Object.prototype.
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-key-1', 'constructor')
        ).toBeUndefined()
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-key-1', 'toString')
        ).toBeUndefined()

        // Switching URL or API key overwrites the single Claude slot rather than accumulating stale keys.
        await saveModelCapabilities('Claude', 'https://proxy.example.com', 'sk-key-2', {
            'claude-proxy-1': { maxOutputTokens: 16000, thinking: { supported: false } },
        })
        expect(Object.keys(localStore)).toEqual([claudeStorageKey])
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-key-1', 'claude-opus-6-0')
        ).toBeUndefined()
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://proxy.example.com', 'sk-key-2', 'claude-proxy-1')
        ).toMatchObject({
            maxOutputTokens: 16000,
            thinking: { supported: false, mode: 'none' },
        })

        // Gemini normalizes `models/` prefix on lookup and stores only `{ thinking }`.
        await saveModelCapabilities('Gemini', 'https://generativelanguage.googleapis.com', 'g-key', {
            'gemini-4-no-think': { thinking: false },
            'gemini-4-neon': { thinking: true },
        })
        expect(
            getCachedModelCapabilitiesSync(
                'Gemini',
                'https://generativelanguage.googleapis.com',
                'g-key',
                'models/gemini-4-no-think'
            )?.thinking?.supported
        ).toBe(false)
        expect(
            getCachedModelCapabilitiesSync(
                'Gemini',
                'https://generativelanguage.googleapis.com',
                'g-key',
                'models/gemini-4-neon'
            )?.thinking
        ).toMatchObject({
            supported: true,
            mode: 'level',
            levels: ['low', 'medium', 'high', 'xhigh'],
        })
    })

    it('hydrates once in extension storage.local, guards cold-read races by epoch, and syncs storage.onChanged per provider', async () => {
        const localStore: Record<string, unknown> = {}
        const listeners: ((
            changes: Record<string, { oldValue?: unknown; newValue?: unknown }>,
            area: string
        ) => void)[] = []
        let markListenerAdded: (() => void) | undefined
        const listenerRegistered = new Promise<void>((resolve) => {
            markListenerAdded = resolve
        })
        let resolveDelayedGet: ((value: Record<string, unknown>) => void) | undefined
        let markGetStarted: (() => void) | undefined
        const delayedGetStarted = new Promise<void>((resolve) => {
            markGetStarted = resolve
        })
        const localGet = vi.fn(async (keys: string[]) => Object.fromEntries(keys.map((key) => [key, localStore[key]])))
        const localSet = vi.fn(async (items: Record<string, unknown>) => {
            Object.assign(localStore, items)
        })
        vi.mocked(utils.getBrowser).mockResolvedValue({
            storage: {
                local: { get: localGet, set: localSet },
                sync: { get: vi.fn(), set: vi.fn() },
                onChanged: {
                    addListener: (cb: (changes: Record<string, { newValue?: unknown }>, area: string) => void) => {
                        listeners.push(cb)
                        markListenerAdded?.()
                    },
                    removeListener: vi.fn(),
                },
            },
        } as never)

        // Cold miss hits storage once, caches null, and subsequent lookups perform 0 storage reads.
        expect(
            await getCachedModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-6-0')
        ).toBeUndefined()
        expect(localGet).toHaveBeenCalledTimes(1)
        expect(
            await getCachedModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-6-0')
        ).toBeUndefined()
        expect(localGet).toHaveBeenCalledTimes(1)

        // Epoch race guard: an in-flight cold read resolving stale data must not clobber a concurrent save.
        clearModelCacheMemory()
        const claudeStorageKey = getExtensionCapabilityCacheKey('Claude')
        localGet.mockImplementationOnce(
            () =>
                new Promise<Record<string, unknown>>((resolve) => {
                    resolveDelayedGet = resolve
                    markGetStarted?.()
                })
        )
        const pendingRead = getCachedModelCapabilities(
            'Claude',
            'https://api.anthropic.com',
            'sk-test',
            'claude-opus-6-0'
        )
        await delayedGetStarted
        await saveModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-test', {
            'claude-opus-6-0': { maxOutputTokens: 96000 },
        })
        resolveDelayedGet?.({
            [claudeStorageKey]: {
                cacheKey: buildModelCacheKey('Claude', 'https://api.anthropic.com', 'sk-test'),
                capabilities: { 'claude-opus-6-0': { maxOutputTokens: 12000 } },
            },
        })
        expect((await pendingRead)?.maxOutputTokens).toBe(96000)
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-6-0')
                ?.maxOutputTokens
        ).toBe(96000)

        // Cross-context storage.onChanged updates Claude without disturbing Gemini.
        await saveModelCapabilities('Gemini', 'https://generativelanguage.googleapis.com', 'g-key', {
            'gemini-4-no-think': { thinking: false },
        })
        await listenerRegistered
        expect(listeners).toHaveLength(1)
        listeners.forEach((cb) =>
            cb(
                {
                    [claudeStorageKey]: {
                        newValue: {
                            cacheKey: buildModelCacheKey('Claude', 'https://api.anthropic.com', 'sk-test'),
                            capabilities: { 'claude-opus-6-0': { maxOutputTokens: 128000 } },
                        },
                    },
                },
                'local'
            )
        )
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-6-0')
                ?.maxOutputTokens
        ).toBe(128000)
        expect(
            getCachedModelCapabilitiesSync(
                'Gemini',
                'https://generativelanguage.googleapis.com',
                'g-key',
                'gemini-4-no-think'
            )?.thinking?.supported
        ).toBe(false)
    })

    it('uses window.localStorage on desktop with cold sync hydration and storage-event synchronization', async () => {
        ;(window as unknown as Record<string, unknown>)['__TAURI__'] = {}
        const claudeKey = getDesktopCapabilityCacheKey('Claude')
        const geminiKey = getDesktopCapabilityCacheKey('Gemini')

        // Cold start sync lookup caches null AND installs the storage listener.
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-desk', 'claude-opus-6-0')
        ).toBeUndefined()

        // Cross-window storage event populates Claude immediately even after a cold null.
        const slotJson = JSON.stringify({
            cacheKey: buildModelCacheKey('Claude', 'https://api.anthropic.com', 'sk-desk'),
            capabilities: SAMPLE_CLAUDE_FACTS,
        })
        window.dispatchEvent(new StorageEvent('storage', { key: claudeKey, newValue: slotJson }))
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-desk', 'claude-opus-6-0')
                ?.maxOutputTokens
        ).toBe(48000)

        // Persisting writes directly to window.localStorage and survives memory reset via sync hydration.
        await saveModelCapabilities('Gemini', 'https://generativelanguage.googleapis.com', 'g-desk', {
            'gemini-4-no-think': { thinking: false },
        })
        expect(window.localStorage.getItem(geminiKey)).toContain('"gemini-4-no-think":{"thinking":false}')
        clearModelCacheMemory()
        expect(
            getCachedModelCapabilitiesSync(
                'Gemini',
                'https://generativelanguage.googleapis.com',
                'g-desk',
                'gemini-4-no-think'
            )?.thinking?.supported
        ).toBe(false)

        // Malformed JSON and key removal clear only the targeted provider slot.
        window.dispatchEvent(new StorageEvent('storage', { key: claudeKey, newValue: '{not-json' }))
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-desk', 'claude-opus-6-0')
        ).toBeUndefined()
        expect(
            getCachedModelCapabilitiesSync(
                'Gemini',
                'https://generativelanguage.googleapis.com',
                'g-desk',
                'gemini-4-no-think'
            )?.thinking?.supported
        ).toBe(false)

        // localStorage.clear() emits key === null and clears all in-memory slots.
        window.localStorage.clear()
        window.dispatchEvent(new StorageEvent('storage', { key: null }))
        expect(
            getCachedModelCapabilitiesSync(
                'Gemini',
                'https://generativelanguage.googleapis.com',
                'g-desk',
                'gemini-4-no-think'
            )
        ).toBeUndefined()
    })

    it('degrades safely to memory-only when desktop localStorage throws', async () => {
        ;(window as unknown as Record<string, unknown>)['__TAURI__'] = {}
        vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
            throw new Error('SecurityError')
        })
        vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
            throw new Error('QuotaExceededError')
        })

        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-desk', 'claude-opus-6-0')
        ).toBeUndefined()

        await expect(
            saveModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-desk', SAMPLE_CLAUDE_FACTS)
        ).resolves.toBeUndefined()
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-desk', 'claude-opus-6-0')
                ?.maxOutputTokens
        ).toBe(48000)
    })

    it('persists and hydrates per-provider raw facts in userscript GM storage', async () => {
        const gmStore: Record<string, unknown> = {}
        const getValue = vi.fn(async (key: string) => gmStore[key])
        const setValue = vi.fn(async (key: string, value: unknown) => {
            gmStore[key] = value
        })
        ;(globalThis as unknown as Record<string, unknown>)['GM'] = { getValue, setValue }

        await saveModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-gm', SAMPLE_CLAUDE_FACTS)
        const gmKey = getUserscriptCapabilityCacheKey('Claude')
        expect(setValue).toHaveBeenCalledWith(gmKey, expect.any(String))

        clearModelCacheMemory()
        const hydrated = await getCachedModelCapabilities(
            'Claude',
            'https://api.anthropic.com',
            'sk-gm',
            'claude-opus-6-0'
        )
        expect(hydrated?.maxOutputTokens).toBe(48000)
        expect(hydrated?.thinking?.levels).toEqual(['low', 'high', 'ultra'])
    })

    it('degrades safely to memory-only when getBrowser throws or is unavailable', async () => {
        vi.mocked(utils.getBrowser).mockRejectedValue(new Error('no browser in test'))
        await saveModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-test', SAMPLE_CLAUDE_FACTS)
        expect(
            await getCachedModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-6-0')
        ).toMatchObject({
            maxOutputTokens: 48000,
            thinking: { levels: ['low', 'high', 'ultra'] },
        })
    })
})
