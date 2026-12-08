import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { IModel } from './interfaces'
import {
    buildModelCacheKey,
    clearModelCacheMemory,
    getCachedModelCapabilities,
    getCachedModelCapabilitiesSync,
    getOrFetchModels,
    MODEL_CACHE_TTL_MS,
    NEGATIVE_CACHE_TTL_MS,
    resetModelCacheForTests,
} from './model-cache'
import * as utils from '../utils'

vi.mock('../utils', () => ({
    getBrowser: vi.fn(),
}))

const SAMPLE_MODELS: IModel[] = [
    {
        id: 'claude-opus-5-5',
        name: 'Claude Opus 5.5',
        capabilities: {
            chat: true,
            maxOutputTokens: 64000,
            thinking: {
                supported: true,
                mode: 'adaptive',
                canDisable: false,
                offLevel: 'low',
                levels: ['low', 'medium', 'high', 'xhigh', 'max'],
                defaultLevel: 'high',
            },
        },
    },
]

describe('model-cache', () => {
    beforeEach(() => {
        vi.useFakeTimers()
        vi.setSystemTime(new Date('2026-12-08T00:00:00Z'))
        resetModelCacheForTests()
        vi.mocked(utils.getBrowser).mockReset()
    })

    afterEach(() => {
        vi.useRealTimers()
    })

    it('builds normalized hashed cache keys without leaking raw API keys', () => {
        const keyA = buildModelCacheKey('Claude', 'https://api.anthropic.com/', '  sk-ant-secret-1 , sk-ant-secret-2 ')
        const keyB = buildModelCacheKey('Claude', 'HTTPS://API.ANTHROPIC.COM', 'sk-ant-secret-1')
        expect(keyA).toBe(keyB)
        expect(keyA).not.toContain('sk-ant-secret-1')
        expect(keyA).toMatch(/^Claude:https:\/\/api\.anthropic\.com:[0-9a-f]{8}$/)
    })

    it('caches within TTL, deduplicates concurrent fetches, and honors forceRefresh', async () => {
        vi.mocked(utils.getBrowser).mockResolvedValue({ storage: { sync: { get: vi.fn(), set: vi.fn() } } } as never)
        let resolveFetch: ((models: IModel[]) => void) | undefined
        const fetcher = vi.fn(
            () =>
                new Promise<IModel[]>((resolve) => {
                    resolveFetch = resolve
                })
        )

        const p1 = getOrFetchModels({
            provider: 'Claude',
            apiUrl: 'https://api.anthropic.com',
            apiKey: 'sk-test',
            fetcher,
        })
        const p2 = getOrFetchModels({
            provider: 'Claude',
            apiUrl: 'https://api.anthropic.com',
            apiKey: 'sk-test',
            fetcher,
        })
        await vi.advanceTimersByTimeAsync(0)
        resolveFetch?.(SAMPLE_MODELS)
        expect(await p1).toEqual(SAMPLE_MODELS)
        expect(await p2).toEqual(SAMPLE_MODELS)
        expect(fetcher).toHaveBeenCalledTimes(1)

        // Memory cache hit within TTL
        const cached = await getOrFetchModels({
            provider: 'Claude',
            apiUrl: 'https://api.anthropic.com',
            apiKey: 'sk-test',
            fetcher,
        })
        expect(cached).toEqual(SAMPLE_MODELS)
        expect(fetcher).toHaveBeenCalledTimes(1)
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-5-5')
        ).toEqual(SAMPLE_MODELS[0].capabilities)

        // Manual refresh bypasses cache
        fetcher.mockResolvedValueOnce([...SAMPLE_MODELS, { id: 'claude-sonnet-5-5', name: 'Claude Sonnet 5.5' }])
        const refreshed = await getOrFetchModels({
            provider: 'Claude',
            apiUrl: 'https://api.anthropic.com',
            apiKey: 'sk-test',
            forceRefresh: true,
            fetcher,
        })
        expect(refreshed).toHaveLength(2)
        expect(fetcher).toHaveBeenCalledTimes(2)

        // Expires after 12h TTL
        vi.advanceTimersByTime(MODEL_CACHE_TTL_MS + 1)
        fetcher.mockResolvedValueOnce(SAMPLE_MODELS)
        await getOrFetchModels({
            provider: 'Claude',
            apiUrl: 'https://api.anthropic.com',
            apiKey: 'sk-test',
            fetcher,
        })
        expect(fetcher).toHaveBeenCalledTimes(3)
    })

    it('never caches fetcher errors', async () => {
        vi.mocked(utils.getBrowser).mockResolvedValue({ storage: { sync: { get: vi.fn(), set: vi.fn() } } } as never)
        const fetcher = vi.fn().mockRejectedValueOnce(new Error('Invalid API key')).mockResolvedValueOnce(SAMPLE_MODELS)

        await expect(
            getOrFetchModels({
                provider: 'Claude',
                apiUrl: 'https://api.anthropic.com',
                apiKey: 'bad-key',
                fetcher,
            })
        ).rejects.toThrow('Invalid API key')

        await expect(
            getOrFetchModels({
                provider: 'Claude',
                apiUrl: 'https://api.anthropic.com',
                apiKey: 'bad-key',
                fetcher,
            })
        ).resolves.toEqual(SAMPLE_MODELS)
        expect(fetcher).toHaveBeenCalledTimes(2)
    })

    it('persists to extension storage.local, uses 5s negative cache, and syncs on storage.onChanged', async () => {
        const localStore: Record<string, unknown> = {}
        const listeners: ((
            changes: Record<string, { oldValue?: unknown; newValue?: unknown }>,
            area: string
        ) => void)[] = []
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
                    },
                    removeListener: vi.fn(),
                },
            },
        } as never)

        // Cold miss hits storage once, then negative cache avoids repeat reads for 5s
        expect(
            await getCachedModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-5-5')
        ).toBe(undefined)
        expect(localGet).toHaveBeenCalledTimes(1)
        expect(
            await getCachedModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-5-5')
        ).toBe(undefined)
        expect(localGet).toHaveBeenCalledTimes(1)

        // After 5s negative-cache TTL, it re-checks storage
        vi.advanceTimersByTime(NEGATIVE_CACHE_TTL_MS + 1)
        expect(
            await getCachedModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-5-5')
        ).toBe(undefined)
        expect(localGet).toHaveBeenCalledTimes(2)

        // Populate via getOrFetchModels, clear memory, and hydrate from storage.local
        await getOrFetchModels({
            provider: 'Claude',
            apiUrl: 'https://api.anthropic.com',
            apiKey: 'sk-test',
            fetcher: async () => SAMPLE_MODELS,
        })
        expect(localSet).toHaveBeenCalledTimes(1)
        clearModelCacheMemory()

        const hydrated = await getCachedModelCapabilities(
            'Claude',
            'https://api.anthropic.com',
            'sk-test',
            'claude-opus-5-5'
        )
        expect(hydrated).toEqual(SAMPLE_MODELS[0].capabilities)

        // Cross-context storage.onChanged clears and rehydrates memory cache
        const key = buildModelCacheKey('Claude', 'https://api.anthropic.com', 'sk-test')
        const updatedModel: IModel = {
            id: 'claude-opus-5-5',
            name: 'Claude Opus 5.5',
            capabilities: { chat: true, maxOutputTokens: 128000 },
        }
        listeners.forEach((cb) =>
            cb(
                {
                    'model-catalog-cache:v1': {
                        newValue: { [key]: { models: [updatedModel], updatedAt: Date.now() } },
                    },
                },
                'local'
            )
        )
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-5-5')
                ?.maxOutputTokens
        ).toBe(128000)
    })

    it('degrades safely to memory-only when getBrowser throws or is unavailable', async () => {
        vi.mocked(utils.getBrowser).mockRejectedValue(new Error('no browser in test'))
        const models = await getOrFetchModels({
            provider: 'Claude',
            apiUrl: 'https://api.anthropic.com',
            apiKey: 'sk-test',
            fetcher: async () => SAMPLE_MODELS,
        })
        expect(models).toEqual(SAMPLE_MODELS)
        expect(
            await getCachedModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-5-5')
        ).toEqual(SAMPLE_MODELS[0].capabilities)
    })

    it('expires in-memory capabilities after 12h TTL for sync and async lookups and applies 5s negative cache', async () => {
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

        await getOrFetchModels({
            provider: 'Claude',
            apiUrl: 'https://api.anthropic.com',
            apiKey: 'sk-test',
            fetcher: async () => SAMPLE_MODELS,
        })
        const readsBeforeExpiry = localGet.mock.calls.length

        vi.advanceTimersByTime(MODEL_CACHE_TTL_MS + 1)

        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-5-5')
        ).toBeUndefined()
        expect(
            await getCachedModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-5-5')
        ).toBeUndefined()
        expect(localGet.mock.calls.length).toBe(readsBeforeExpiry + 1)

        // Second lookup within 5s negative-cache TTL should not re-read storage
        expect(
            await getCachedModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-5-5')
        ).toBeUndefined()
        expect(localGet.mock.calls.length).toBe(readsBeforeExpiry + 1)
    })

    it('rehydrates fresher persisted capabilities when memory expires and skips expired storage.onChanged entries', async () => {
        const localStore: Record<string, unknown> = {}
        const listeners: ((
            changes: Record<string, { oldValue?: unknown; newValue?: unknown }>,
            area: string
        ) => void)[] = []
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
                    },
                    removeListener: vi.fn(),
                },
            },
        } as never)

        await getOrFetchModels({
            provider: 'Claude',
            apiUrl: 'https://api.anthropic.com',
            apiKey: 'sk-test',
            fetcher: async () => SAMPLE_MODELS,
        })

        vi.advanceTimersByTime(MODEL_CACHE_TTL_MS + 1)

        const key = buildModelCacheKey('Claude', 'https://api.anthropic.com', 'sk-test')
        const refreshedModel: IModel = {
            id: 'claude-opus-5-5',
            name: 'Claude Opus 5.5',
            capabilities: { chat: true, maxOutputTokens: 128000 },
        }
        localStore['model-catalog-cache:v1'] = {
            [key]: { models: [refreshedModel], updatedAt: Date.now() },
        }

        const hydrated = await getCachedModelCapabilities(
            'Claude',
            'https://api.anthropic.com',
            'sk-test',
            'claude-opus-5-5'
        )
        expect(hydrated?.maxOutputTokens).toBe(128000)
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-5-5')
                ?.maxOutputTokens
        ).toBe(128000)

        // An expired entry pushed via storage.onChanged should not populate memoryCache
        listeners.forEach((cb) =>
            cb(
                {
                    'model-catalog-cache:v1': {
                        newValue: {
                            [key]: { models: [SAMPLE_MODELS[0]], updatedAt: Date.now() - MODEL_CACHE_TTL_MS - 1 },
                        },
                    },
                },
                'local'
            )
        )
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-test', 'claude-opus-5-5')
        ).toBeUndefined()
    })
})
