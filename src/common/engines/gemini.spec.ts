import { beforeEach, describe, expect, it, vi } from 'vitest'

const fetcher = vi.fn()
const storageSet = vi.fn()
const storageGet = vi.fn(async () => ({}))
const mockMarkPerf = vi.fn()
const mockSetPerfMeta = vi.fn()

vi.mock('../universal-fetch', () => ({
    getUniversalFetch: () => fetcher,
}))

vi.mock('../perf', () => ({
    markPerf: (...args: unknown[]) => mockMarkPerf(...args),
    setPerfMeta: (...args: unknown[]) => mockSetPerfMeta(...args),
}))

vi.mock('../utils', () => ({
    fetchSSE: vi.fn(),
    getSettings: vi.fn(async () => ({
        geminiAPIURL: 'https://generativelanguage.googleapis.com',
        geminiAPIKey: 'test-key',
        geminiAPIModel: 'gemini-4-carbon',
        thinkingEnabled: false,
    })),
    getBrowser: vi.fn(async () => ({
        storage: { local: { get: storageGet, set: storageSet } },
    })),
}))

import { fetchSSE, getSettings } from '../utils'
import { Gemini, resolveGeminiThinkingConfig } from './gemini'
import { buildModelCacheKey, resetModelCacheForTests } from './model-cache'
import { GEMINI_FALLBACK_MODELS, isGeminiChatModel, isGeminiDeprecatedModel } from './model-capabilities'

const jsonResponse = (status: number, body: unknown) => ({
    ok: status >= 200 && status < 300,
    status,
    statusText: status === 200 ? 'OK' : 'Bad Request',
    json: async () => body,
})

describe('Gemini.listModels', () => {
    beforeEach(() => {
        resetModelCacheForTests()
        fetcher.mockReset()
        storageSet.mockReset()
        storageGet.mockReset()
        storageGet.mockResolvedValue({})
        mockMarkPerf.mockReset()
        mockSetPerfMeta.mockReset()
        vi.mocked(getSettings).mockResolvedValue({
            geminiAPIURL: 'https://generativelanguage.googleapis.com',
            geminiAPIKey: 'test-key',
            geminiAPIModel: 'gemini-4-carbon',
            thinkingEnabled: false,
        } as never)
    })

    it('returns the built-in list without fetching when there is no API key', async () => {
        expect(await new Gemini().listModels(undefined)).toEqual(GEMINI_FALLBACK_MODELS)
        expect(await new Gemini().listModels('   ')).toEqual(GEMINI_FALLBACK_MODELS)
        expect(fetcher).not.toHaveBeenCalled()
    })

    it('builds the built-in list only from models the live filter would also show', () => {
        const ids = GEMINI_FALLBACK_MODELS.map((model) => model.id)
        expect(new Set(ids).size).toBe(ids.length)
        expect(ids.filter((id) => !isGeminiChatModel({ name: id }) || isGeminiDeprecatedModel({ name: id }))).toEqual(
            []
        )
    })

    it('filters non-chat and deprecated models, keeps displayName/description, and caches capabilities', async () => {
        fetcher.mockResolvedValue(
            jsonResponse(200, {
                models: [
                    {
                        name: 'models/gemini-4-neon',
                        displayName: 'Gemini 4 Neon',
                        description: 'Flagship reasoning model.',
                        inputTokenLimit: 1048576,
                        outputTokenLimit: 65536,
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                    {
                        name: 'models/gemini-3.5-flash-lite',
                        displayName: 'Gemini 3.5 Flash-Lite',
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                    {
                        name: 'models/gemma-3-27b-it',
                        displayName: 'Gemma 3 27B',
                        supportedGenerationMethods: ['generateContent'],
                    },
                    // Non-deprecated 2.5 Flash-Lite (restricted to existing 2.5 users) -> kept,
                    // even if description text mentions deprecated models.
                    {
                        name: 'models/gemini-2.5-flash-lite',
                        displayName: 'Gemini 2.5 Flash-Lite',
                        description: 'Not deprecated; supersedes deprecated preview endpoints.',
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                    // Deprecated / auto-routed models -> excluded by ID
                    {
                        name: 'models/gemini-2.5-flash-lite-preview-09-2025',
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                    {
                        name: 'models/gemini-2.5-flash',
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                    {
                        name: 'models/gemini-2.5-pro',
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                    {
                        name: 'models/gemini-2.0-flash',
                        supportedGenerationMethods: ['generateContent'],
                    },
                    {
                        name: 'models/gemini-3.5-flash',
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                    {
                        name: 'models/gemini-3.1-flash-lite-preview',
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                    {
                        name: 'models/gemini-3-pro-preview',
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                    {
                        name: 'models/gemini-3.7-flash',
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                    {
                        name: 'models/gemini-4-argon',
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                    // Non-chat -> excluded
                    { name: 'models/text-embedding-004', supportedGenerationMethods: ['embedContent'] },
                    { name: 'models/gemini-3.8-flash-tts', supportedGenerationMethods: ['generateContent'] },
                    { name: 'models/nano-banana-pro-preview', supportedGenerationMethods: ['generateContent'] },
                    { name: 'models/gemini-robotics-er-2-preview', supportedGenerationMethods: ['generateContent'] },
                    { name: 'models/genie-4', supportedGenerationMethods: ['generateContent'] },
                    { name: 'models/gemini-3.5-transcribe', supportedGenerationMethods: ['generateContent'] },
                    { name: 'models/antigravity-preview-09-2026', supportedGenerationMethods: ['generateContent'] },
                    { name: 'models/gemini-decision-1', supportedGenerationMethods: ['generateContent'] },
                    {
                        name: 'models/gemini-3.1-pro-preview-customtools',
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                ],
            })
        )

        const models = await new Gemini().listModels('key')
        expect(models.map((m) => m.id)).toEqual([
            'gemini-4-neon',
            'gemini-3.5-flash-lite',
            'gemma-3-27b-it',
            'gemini-2.5-flash-lite',
        ])
        expect(models[0]).toMatchObject({
            id: 'gemini-4-neon',
            name: 'Gemini 4 Neon',
            description: 'Flagship reasoning model.',
            capabilities: {
                thinking: {
                    supported: true,
                    mode: 'level',
                    levels: ['low', 'medium', 'high', 'xhigh'],
                    defaultLevel: 'high',
                },
            },
        })
        expect(models[2].capabilities?.thinking?.supported).toBe(false)
        expect(storageSet).toHaveBeenCalledTimes(1)
        const storedPayload = storageSet.mock.calls[0][0] as Record<string, Record<string, unknown>>
        expect(Object.keys(storedPayload)).toEqual(['model-capability-cache:Gemini'])
        const geminiSlot = storedPayload['model-capability-cache:Gemini']
        expect(geminiSlot.cacheKey).toBe(
            buildModelCacheKey('Gemini', 'https://generativelanguage.googleapis.com', 'key')
        )
        expect(geminiSlot).not.toHaveProperty('models')
        expect(geminiSlot).not.toHaveProperty('updatedAt')
        expect(geminiSlot.capabilities).toMatchObject({
            'gemini-4-neon': { thinking: true },
            'gemma-3-27b-it': { thinking: false },
            'gemini-2.5-flash-lite': { thinking: true },
            // Raw facts are collected before non-chat/deprecated filtering so manually entered models keep API facts.
            'gemini-2.5-pro': { thinking: true },
            'gemini-3.8-flash-tts': { thinking: false },
        })

        // Sequential calls always fetch fresh models (no full model list cache).
        await new Gemini().listModels('key')
        expect(fetcher).toHaveBeenCalledTimes(2)
    })

    it('deduplicates concurrent listModels calls for the same endpoint and key', async () => {
        let resolveResp: ((resp: unknown) => void) | undefined
        let markStarted: (() => void) | undefined
        const fetchStarted = new Promise<void>((resolve) => {
            markStarted = resolve
        })
        fetcher.mockImplementationOnce(
            () =>
                new Promise((resolve) => {
                    resolveResp = resolve
                    markStarted?.()
                })
        )

        const p1 = new Gemini().listModels('key')
        const p2 = new Gemini().listModels('key')
        await fetchStarted
        resolveResp?.(
            jsonResponse(200, {
                models: [
                    { name: 'models/gemini-4-neon', supportedGenerationMethods: ['generateContent'], thinking: true },
                ],
            })
        )

        const [m1, m2] = await Promise.all([p1, p2])
        expect(m1.map((m) => m.id)).toEqual(['gemini-4-neon'])
        expect(m2.map((m) => m.id)).toEqual(['gemini-4-neon'])
        expect(fetcher).toHaveBeenCalledTimes(1)
    })

    it('paginates nextPageToken with cycle protection and avoids duplicate /v1beta in saved geminiAPIURL', async () => {
        vi.mocked(getSettings).mockResolvedValueOnce({
            geminiAPIURL: 'https://proxy.example.com/v1beta/',
            geminiAPIKey: 'key',
            geminiAPIModel: 'gemini-4-carbon',
            thinkingEnabled: false,
        } as never)
        fetcher
            .mockResolvedValueOnce(
                jsonResponse(200, {
                    models: [{ name: 'models/gemini-4-neon', supportedGenerationMethods: ['generateContent'] }],
                    nextPageToken: 'page-2',
                })
            )
            .mockResolvedValueOnce(
                jsonResponse(200, {
                    models: [{ name: 'models/gemini-4-carbon', supportedGenerationMethods: ['generateContent'] }],
                    nextPageToken: 'page-2', // repeated token should stop pagination
                })
            )

        const models = await new Gemini().listModels('key')
        expect(models.map((m) => m.id)).toEqual(['gemini-4-neon', 'gemini-4-carbon'])
        expect(fetcher).toHaveBeenCalledTimes(2)
        expect(fetcher.mock.calls[0][0]).toBe('https://proxy.example.com/v1beta/models?key=key&pageSize=1000')
        expect(fetcher.mock.calls[1][0]).toBe(
            'https://proxy.example.com/v1beta/models?key=key&pageSize=1000&pageToken=page-2'
        )
    })

    it('handles userscriptFetch responses without .ok and with synchronous resp.json()', async () => {
        fetcher.mockResolvedValueOnce({
            status: 200,
            statusText: 'OK',
            json: () => ({
                models: [{ name: 'models/gemini-3.5-flash-lite', supportedGenerationMethods: ['generateContent'] }],
            }),
        })
        const models = await new Gemini().listModels('key')
        expect(models.map((m) => m.id)).toEqual(['gemini-3.5-flash-lite'])

        fetcher.mockResolvedValueOnce({
            status: 401,
            statusText: 'Unauthorized',
            json: () => {
                throw new Error('not json')
            },
        })
        await expect(new Gemini().listModels('bad-key')).rejects.toThrow('401 Unauthorized')
    })

    it("throws the API's error message instead of returning an empty list", async () => {
        fetcher.mockResolvedValue(
            jsonResponse(400, { error: { code: 400, message: 'API key not valid. Please pass a valid API key.' } })
        )
        await expect(new Gemini().listModels('bad')).rejects.toThrow('API key not valid')
        expect(storageSet).not.toHaveBeenCalled()
    })

    it('throws a status message when the error body is not JSON', async () => {
        fetcher.mockResolvedValue({
            ok: false,
            status: 403,
            statusText: 'Forbidden',
            json: async () => {
                throw new Error('not json')
            },
        })
        await expect(new Gemini().listModels('key')).rejects.toThrow('403 Forbidden')
    })

    it('throws without caching when a 200 response body is not valid JSON', async () => {
        fetcher.mockResolvedValue({
            ok: true,
            status: 200,
            statusText: 'OK',
            json: async () => {
                throw new Error('unexpected token <')
            },
        })
        await expect(new Gemini().listModels('key')).rejects.toThrow('200 OK')
        expect(storageSet).not.toHaveBeenCalled()
    })
})

// Thinking support matrix per
// https://ai.google.dev/gemini-api/docs/generate-content/thinking
describe('resolveGeminiThinkingConfig', () => {
    describe('thinking disabled', () => {
        it('disables 2.5 Flash and Flash-Lite via thinkingBudget 0', () => {
            expect(resolveGeminiThinkingConfig('gemini-2.5-flash', false, true)).toEqual({ thinkingBudget: 0 })
            expect(resolveGeminiThinkingConfig('gemini-2.5-flash-lite', false, true)).toEqual({ thinkingBudget: 0 })
            expect(resolveGeminiThinkingConfig('gemini-2.5-flash-lite-preview-04-2025', false, true)).toEqual({
                thinkingBudget: 0,
            })
        })

        it('uses the minimum budget 128 for 2.5 Pro since thinking cannot be disabled', () => {
            expect(resolveGeminiThinkingConfig('gemini-2.5-pro', false, true)).toEqual({ thinkingBudget: 128 })
            expect(resolveGeminiThinkingConfig('gemini-2.5-pro-preview-06-05', false, true)).toEqual({
                thinkingBudget: 128,
            })
        })

        it('uses minimal thinkingLevel for 3.x / Robotics ER 2 models that accept it', () => {
            expect(resolveGeminiThinkingConfig('gemini-3-flash-preview', false, true)).toEqual({
                thinkingLevel: 'minimal',
            })
            expect(resolveGeminiThinkingConfig('gemini-3.6-flash', false, true)).toEqual({
                thinkingLevel: 'minimal',
            })
            expect(resolveGeminiThinkingConfig('gemini-3.5-flash', false, true)).toEqual({
                thinkingLevel: 'minimal',
            })
            expect(resolveGeminiThinkingConfig('gemini-3.1-flash-lite', false, true)).toEqual({
                thinkingLevel: 'minimal',
            })
            expect(resolveGeminiThinkingConfig('gemini-3.5-flash-lite', false, true)).toEqual({
                thinkingLevel: 'minimal',
            })
            expect(resolveGeminiThinkingConfig('gemini-3.1-flash-lite-image', false, true)).toEqual({
                thinkingLevel: 'minimal',
            })
            expect(resolveGeminiThinkingConfig('gemini-robotics-er-2-preview', false, true)).toEqual({
                thinkingLevel: 'minimal',
            })
        })

        it('uses low thinkingLevel where minimal is rejected (Pro, 3.8, Gemini 4)', () => {
            expect(resolveGeminiThinkingConfig('gemini-3-pro-preview', false, true)).toEqual({
                thinkingLevel: 'low',
            })
            expect(resolveGeminiThinkingConfig('gemini-3.1-pro-preview', false, true)).toEqual({
                thinkingLevel: 'low',
            })
            expect(resolveGeminiThinkingConfig('gemini-3.8-flash', false, true)).toEqual({
                thinkingLevel: 'low',
            })
            expect(resolveGeminiThinkingConfig('gemini-3.7-flash', false, true)).toEqual({
                thinkingLevel: 'low',
            })
            expect(resolveGeminiThinkingConfig('gemini-4-neon', false, true)).toEqual({
                thinkingLevel: 'low',
            })
            expect(resolveGeminiThinkingConfig('gemini-4-carbon', false, true)).toEqual({
                thinkingLevel: 'low',
            })
            expect(resolveGeminiThinkingConfig('gemini-4-argon', false, true)).toEqual({
                thinkingLevel: 'low',
            })
        })

        it('uses minimal thinkingLevel for Gemma 4 (its documented "off" value)', () => {
            expect(resolveGeminiThinkingConfig('gemma-4-26b-a4b-it', false, true)).toEqual({
                thinkingLevel: 'minimal',
            })
            expect(resolveGeminiThinkingConfig('gemma-4-31b-it', false, true)).toEqual({
                thinkingLevel: 'minimal',
            })
        })

        it('uses thinkingLevel for *-latest aliases which track the newest generation', () => {
            expect(resolveGeminiThinkingConfig('gemini-flash-latest', false, true)).toEqual({
                thinkingLevel: 'low',
            })
            expect(resolveGeminiThinkingConfig('gemini-pro-latest', false, true)).toEqual({
                thinkingLevel: 'low',
            })
            expect(resolveGeminiThinkingConfig('gemini-flash-lite-latest', false, true)).toEqual({
                thinkingLevel: 'minimal',
            })
        })

        it('omits thinkingConfig for unclassified and non-thinking families instead of guessing', () => {
            expect(resolveGeminiThinkingConfig('gemini-omni-flash-preview', false, true)).toBeUndefined()
            expect(resolveGeminiThinkingConfig('deep-research-preview-04-2026', false, true)).toBeUndefined()
            expect(resolveGeminiThinkingConfig('nano-banana-pro-preview', false, true)).toBeUndefined()
            expect(resolveGeminiThinkingConfig('gemma-3-27b-it', false)).toBeUndefined()
            expect(resolveGeminiThinkingConfig('gemini-2.0-flash', false)).toBeUndefined()
        })
    })

    describe('thinking enabled', () => {
        it('sends native default and clamped explicit thinkingLevel values for level-mode models', () => {
            expect(resolveGeminiThinkingConfig('gemini-4-neon', true, true)).toEqual({ thinkingLevel: 'high' })
            expect(resolveGeminiThinkingConfig('gemini-4-neon', true, true, 'xhigh')).toEqual({
                thinkingLevel: 'xhigh',
            })
            expect(resolveGeminiThinkingConfig('gemini-4-carbon', true, true)).toEqual({ thinkingLevel: 'medium' })
            expect(resolveGeminiThinkingConfig('gemini-4-carbon', true, true, 'xhigh')).toEqual({
                thinkingLevel: 'high',
            })
            expect(resolveGeminiThinkingConfig('gemini-3-flash-preview', true, true)).toEqual({
                thinkingLevel: 'high',
            })
            expect(resolveGeminiThinkingConfig('gemini-3-pro-preview', true, true, 'medium')).toEqual({
                thinkingLevel: 'low',
            })
            expect(resolveGeminiThinkingConfig('gemini-4-argon', true, true)).toEqual({ thinkingLevel: 'medium' })
        })

        it('maps explicit levels to token budgets for Gemini 2.5 models', () => {
            expect(resolveGeminiThinkingConfig('gemini-2.5-flash-lite', true, true)).toEqual({ thinkingBudget: 8192 })
            expect(resolveGeminiThinkingConfig('gemini-2.5-flash', true, true, 'low')).toEqual({ thinkingBudget: 1024 })
            expect(resolveGeminiThinkingConfig('gemini-2.5-pro', true, true, 'high')).toEqual({
                thinkingBudget: 24576,
            })
        })

        it('enables thinking on Gemma 4 via thinkingLevel high (toggle-only)', () => {
            expect(resolveGeminiThinkingConfig('gemma-4-26b-a4b-it', true, true)).toEqual({
                thinkingLevel: 'high',
            })
            expect(resolveGeminiThinkingConfig('gemma-4-26b-a4b-it', true, true, 'low')).toEqual({
                thinkingLevel: 'high',
            })
        })

        it('omits thinkingConfig for unclassified families', () => {
            expect(resolveGeminiThinkingConfig('gemini-omni-flash-preview', true, true)).toBeUndefined()
        })
    })

    describe('models that reject thinkingConfig', () => {
        it('returns undefined when the models API reports thinking is unsupported', () => {
            expect(resolveGeminiThinkingConfig('gemini-2.5-flash-preview-tts', false, false)).toBeUndefined()
            expect(resolveGeminiThinkingConfig('gemini-3.8-flash-tts', true, false)).toBeUndefined()
            expect(resolveGeminiThinkingConfig('aqa', false, false)).toBeUndefined()
        })
    })

    describe('unknown capability (manually typed or stale list)', () => {
        it('falls back to name-based rules and strips models/ prefix', () => {
            expect(resolveGeminiThinkingConfig('models/gemini-3-flash-preview', false)).toEqual({
                thinkingLevel: 'minimal',
            })
            expect(resolveGeminiThinkingConfig('gemini-2.5-flash', false)).toEqual({ thinkingBudget: 0 })
            expect(resolveGeminiThinkingConfig('gemini-2.5-pro', false)).toEqual({ thinkingBudget: 128 })
        })
    })
})

describe('Gemini capability cache without storage.local', () => {
    it('never writes the cache into storage.sync (the settings file on desktop)', async () => {
        vi.resetModules()
        const syncSet = vi.fn()
        vi.doMock('../utils', () => ({
            fetchSSE: vi.fn(),
            getSettings: vi.fn(async () => ({ geminiAPIURL: 'https://generativelanguage.googleapis.com' })),
            getBrowser: vi.fn(async () => ({ storage: { sync: { get: vi.fn(), set: syncSet } } })),
        }))
        const { Gemini: FreshGemini } = await import('./gemini')
        const { resetModelCacheForTests: resetFreshCache } = await import('./model-cache')
        resetFreshCache()
        fetcher.mockResolvedValue(
            jsonResponse(200, {
                models: [{ name: 'models/gemini-3.5-flash-lite', supportedGenerationMethods: ['generateContent'] }],
            })
        )
        const models = await new FreshGemini().listModels('key')
        expect(models.map((m) => m.id)).toEqual(['gemini-3.5-flash-lite'])
        expect(syncSet).not.toHaveBeenCalled()
        vi.doUnmock('../utils')
    })
})

describe('Gemini.sendMessage request, caching, streaming & [ttft]', () => {
    beforeEach(() => {
        resetModelCacheForTests()
        fetcher.mockReset()
        storageSet.mockReset()
        storageGet.mockReset()
        storageGet.mockResolvedValue({})
        vi.mocked(fetchSSE).mockReset()
        mockMarkPerf.mockReset()
        mockSetPerfMeta.mockReset()
        vi.mocked(getSettings).mockResolvedValue({
            geminiAPIURL: 'https://generativelanguage.googleapis.com',
            geminiAPIKey: 'test-key',
            geminiAPIModel: 'gemini-4-neon',
            thinkingEnabled: false,
            geminiThinkingLevel: 'high',
        } as never)
    })

    const eventsFor = (chunks: unknown[]) => {
        vi.mocked(fetchSSE).mockImplementationOnce(async (_url, options) => {
            const onMessage = (options as { onMessage: (msg: string) => Promise<void> }).onMessage
            for (const chunk of chunks) {
                await onMessage(JSON.stringify(chunk))
            }
        })
    }

    const send = async (
        chunks: unknown[],
        overrides?: { modelOverride?: string; thinkingEnabled?: boolean; thinkingLevel?: string }
    ) => {
        eventsFor(chunks)
        const onMessage = vi.fn().mockResolvedValue(undefined)
        const onError = vi.fn()
        const onFinished = vi.fn()
        await new Gemini().sendMessage({
            rolePrompt: 'You are a translator',
            commandPrompt: 'Translate hello',
            modelOverride: overrides?.modelOverride ?? 'gemini-2.5-flash',
            thinkingEnabled: overrides?.thinkingEnabled,
            thinkingLevel: overrides?.thinkingLevel,
            onMessage,
            onError,
            onFinished,
            signal: new AbortController().signal,
        })
        const [url, options] = vi.mocked(fetchSSE).mock.calls.at(-1) ?? []
        const body = options?.body ? JSON.parse(options.body as string) : undefined
        return { onMessage, onError, onFinished, url, body }
    }

    it('uses req.thinkingEnabled/thinkingLevel, normalizes models/ prefix, and emits [ttft] metadata', async () => {
        const { url, body } = await send(
            [{ candidates: [{ content: { parts: [{ text: '你好' }], role: 'model' }, finishReason: 'STOP' }] }],
            { modelOverride: 'models/gemini-4-neon', thinkingEnabled: true, thinkingLevel: 'xhigh' }
        )

        expect(url).toBe(
            'https://generativelanguage.googleapis.com/v1beta/models/gemini-4-neon:streamGenerateContent?key=test-key&alt=sse'
        )
        expect(body.generationConfig).toEqual({ thinkingConfig: { thinkingLevel: 'xhigh' } })
        expect(mockSetPerfMeta).toHaveBeenCalledWith('model', 'gemini-4-neon')
        expect(mockSetPerfMeta).toHaveBeenCalledWith('thinking', 'level:xhigh')
        expect(mockMarkPerf).toHaveBeenCalledWith('request')
        expect(mockMarkPerf).toHaveBeenCalledWith('first-token')
    })

    it('reads cached capabilities at 0ms and omits thinkingConfig when API marks model non-thinking', async () => {
        fetcher.mockResolvedValueOnce(
            jsonResponse(200, {
                models: [
                    {
                        name: 'models/gemini-4-neon',
                        supportedGenerationMethods: ['generateContent'],
                        thinking: true,
                    },
                    {
                        name: 'models/gemini-4-fast-no-think',
                        supportedGenerationMethods: ['generateContent'],
                    },
                ],
            })
        )
        await new Gemini().listModels('test-key')
        expect(fetcher).toHaveBeenCalledTimes(1)

        const { body } = await send(
            [{ candidates: [{ content: { parts: [{ text: 'ok' }], role: 'model' }, finishReason: 'STOP' }] }],
            { modelOverride: 'gemini-4-fast-no-think', thinkingEnabled: true, thinkingLevel: 'high' }
        )

        expect(fetcher).toHaveBeenCalledTimes(1)
        expect(body.generationConfig).toEqual({})
        expect(mockSetPerfMeta).toHaveBeenCalledWith('thinking', 'unsupported')
    })

    it('skips thought parts, joins multiple visible parts, and marks first-token only on visible text', async () => {
        const { onMessage, onError, onFinished } = await send(
            [
                {
                    candidates: [
                        {
                            content: {
                                parts: [{ thought: true, text: 'Internal reasoning...' }],
                                role: 'model',
                            },
                        },
                    ],
                },
                {
                    candidates: [
                        {
                            content: {
                                parts: [{ thought: true, text: 'Still thinking...' }, { text: '你' }, { text: '好' }],
                                role: 'model',
                            },
                        },
                    ],
                },
                {
                    candidates: [
                        {
                            content: {
                                parts: [{ thoughtSignature: 'sig' }, { text: '世界' }],
                                role: 'model',
                            },
                            finishReason: 'STOP',
                        },
                    ],
                },
            ],
            { modelOverride: 'gemini-4-neon', thinkingEnabled: true, thinkingLevel: 'high' }
        )

        expect(onMessage.mock.calls.map((call) => call[0].content)).toEqual(['你好', '世界'])
        expect(onFinished).toHaveBeenCalledWith('stop')
        expect(onError).not.toHaveBeenCalled()
        expect(mockMarkPerf.mock.calls.filter((call) => call[0] === 'first-token')).toHaveLength(1)
    })

    it('keeps a STOP chunk that still carries text, and finishes as stop', async () => {
        const { onMessage, onError, onFinished } = await send([
            {
                candidates: [
                    {
                        content: { parts: [{ text: '你好' }], role: 'model' },
                        finishReason: 'STOP',
                    },
                ],
            },
        ])
        expect(onMessage).toHaveBeenCalledWith({ content: '你好', role: '' })
        expect(onFinished).toHaveBeenCalledWith('stop')
        expect(onError).not.toHaveBeenCalled()
    })

    it('emits the last text segment when it shares a chunk with MAX_TOKENS', async () => {
        const { onMessage, onError, onFinished } = await send([
            { candidates: [{ content: { parts: [{ text: '你好' }], role: 'model' } }] },
            {
                candidates: [
                    {
                        content: { parts: [{ text: '世界' }], role: 'model' },
                        finishReason: 'MAX_TOKENS',
                    },
                ],
            },
        ])
        expect(onMessage.mock.calls.map((call) => call[0].content)).toEqual(['你好', '世界'])
        expect(onFinished).toHaveBeenCalledWith('max_tokens')
        expect(onError).not.toHaveBeenCalled()
    })

    it('finishes a STOP candidate that has no content instead of throwing', async () => {
        const { onMessage, onError, onFinished } = await send([
            { candidates: [{ content: { parts: [{ text: '你好' }], role: 'model' } }] },
            { candidates: [{ finishReason: 'STOP', index: 0 }] },
        ])
        expect(onMessage).toHaveBeenCalledWith({ content: '你好', role: '' })
        expect(onFinished).toHaveBeenCalledWith('stop')
        expect(onError).not.toHaveBeenCalled()
    })

    it('throws AbortError without calling fetchSSE or stamping perf trace when signal aborts during setup', async () => {
        const controller = new AbortController()
        vi.mocked(getSettings).mockImplementationOnce(async () => {
            controller.abort()
            return {
                geminiAPIURL: 'https://generativelanguage.googleapis.com',
                geminiAPIKey: 'test-key',
                geminiAPIModel: 'gemini-4-neon',
                thinkingEnabled: false,
            } as never
        })

        await expect(
            new Gemini().sendMessage({
                rolePrompt: 'translator',
                commandPrompt: 'hello',
                onMessage: vi.fn(),
                onError: vi.fn(),
                onFinished: vi.fn(),
                signal: controller.signal,
            })
        ).rejects.toMatchObject({ name: 'AbortError' })
        expect(fetchSSE).not.toHaveBeenCalled()
        expect(mockSetPerfMeta).not.toHaveBeenCalled()
        expect(mockMarkPerf).not.toHaveBeenCalled()
    })
})
