/* eslint-disable camelcase */
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { Claude } from './claude'
import { isAdaptiveThinkingOnly } from './claude-request'
import { getCachedModelCapabilitiesSync, resetModelCacheForTests, saveModelCapabilities } from './model-cache'
import { CLAUDE_FALLBACK_MODELS } from './model-capabilities'
import { markPerf, setPerfMeta } from '../perf'
import { getUniversalFetch } from '../universal-fetch'
import { fetchSSE, getSettings } from '../utils'

vi.mock('../utils', () => {
    return {
        fetchSSE: vi.fn(),
        getSettings: vi.fn(),
    }
})

vi.mock('../universal-fetch', () => ({
    getUniversalFetch: vi.fn(),
}))

vi.mock('../perf', () => ({
    markPerf: vi.fn(),
    setPerfMeta: vi.fn(),
}))

interface MockFetchSSEOptions {
    body?: BodyInit | null
    onMessage: (data: string) => Promise<void>
}

interface SendOptions {
    thinkingEnabled?: boolean
    thinkingLevel?: string
    claudeThinking?: boolean
    claudeThinkingLevel?: string
    events?: object[]
}

const MODEL_LIST: [string, boolean][] = [
    ['claude-opus-5-5', true],
    ['claude-fable-5-2', true],
    ['claude-haiku-5-5', true],
    ['claude-sonnet-5-5', true],
    ['claude-fable-5-1', true],
    ['claude-opus-5', true],
    ['claude-sonnet-5', true],
    ['claude-fable-5', true],
    ['claude-opus-4-8', true],
    ['claude-opus-4-7', true],
    ['claude-sonnet-4-6', false],
    ['claude-opus-4-6', false],
    ['claude-opus-4-5-20251101', false],
    ['claude-haiku-4-5-20251001', false],
]

const MESSAGES = [{ role: 'user', content: 'You are a translator\n\nTranslate hello to Chinese' }]

function mockJsonResponse(status: number, body: unknown, options: { omitOk?: boolean; statusText?: string } = {}) {
    const resp: Record<string, unknown> = {
        status,
        statusText: options.statusText ?? '',
        json: async () => body,
    }
    if (!options.omitOk) {
        resp.ok = status >= 200 && status < 300
    }
    return resp
}

async function send(model: string, opts: SendOptions = {}) {
    vi.mocked(getSettings).mockResolvedValue({
        claudeAPIKey: 'test-api-key',
        claudeAPIModel: model,
        claudeAPIURL: 'https://api.anthropic.com',
        claudeAPIURLPath: '/v1/messages',
        claudeThinking: opts.claudeThinking ?? false,
        claudeThinkingLevel: opts.claudeThinkingLevel ?? 'medium',
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as any)
    let body = ''
    vi.mocked(fetchSSE).mockImplementationOnce(async (_input: string, options: MockFetchSSEOptions) => {
        body = options.body as string
        for (const event of opts.events ?? []) {
            await options.onMessage(JSON.stringify(event))
        }
    })
    const onMessage = vi.fn().mockResolvedValue(undefined)
    const onError = vi.fn()
    const onFinished = vi.fn()
    await new Claude().sendMessage({
        rolePrompt: 'You are a translator',
        commandPrompt: 'Translate hello to Chinese',
        thinkingEnabled: opts.thinkingEnabled,
        thinkingLevel: opts.thinkingLevel,
        onMessage,
        onError,
        onFinished,
        signal: new AbortController().signal,
    })
    return { body, parsed: JSON.parse(body), onMessage, onError, onFinished }
}

describe('isAdaptiveThinkingOnly', () => {
    it('has an answer for every id of the curated fallback model list', () => {
        expect(CLAUDE_FALLBACK_MODELS.map((model) => model.id)).toEqual(MODEL_LIST.map(([id]) => id))
    })

    it.each(MODEL_LIST)('%s: %s', (id, expected) => {
        expect(isAdaptiveThinkingOnly(id)).toBe(expected)
    })

    it.each([
        ['claude-mythos-5-1', true],
        ['anthropic.claude-haiku-5-5', true],
        ['anthropic/claude-opus-4.7', true],
        ['claude-haiku-4-5', false],
        ['claude-sonnet-4-5-20250929', false],
        ['claude-opus-4-1-20250805', false],
        ['claude-opus-4-20250514', false],
        ['claude-sonnet-4-20250514', false],
        ['claude-3-7-sonnet-20250219', false],
        ['claude-3-5-sonnet-20241022', false],
        ['claude-3-5-haiku-20241022', false],
        ['claude-3-haiku-20240307', false],
        ['claude-haiku-4-5@20251001', false],
        ['anthropic.claude-haiku-4-5', false],
        ['anthropic.claude-3-5-sonnet-20241022-v2:0', false],
        ['anthropic/claude-sonnet-4-5', false],
        ['anthropic/claude-sonnet-4.5', false],
    ])('%s: %s', (id, expected) => {
        expect(isAdaptiveThinkingOnly(id)).toBe(expected)
    })

    it.each(['my-claude-deployment', 'claude-mythos-preview', 'claude-opus-55', ''])('%j: false', (id) => {
        expect(isAdaptiveThinkingOnly(id)).toBe(false)
    })
})

describe('Claude listModels', () => {
    beforeEach(() => {
        vi.clearAllMocks()
        resetModelCacheForTests()
        vi.mocked(getSettings).mockResolvedValue({
            claudeAPIKey: 'test-api-key',
            claudeAPIURL: 'https://api.anthropic.com',
            claudeAPIURLPath: '/v1/messages',
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
        } as any)
    })

    it('returns the built-in list without fetching when API key is missing', async () => {
        const mockFetch = vi.fn()
        vi.mocked(getUniversalFetch).mockReturnValue(mockFetch as never)
        expect(await new Claude().listModels(undefined)).toEqual(CLAUDE_FALLBACK_MODELS)
        expect(await new Claude().listModels('   ')).toEqual(CLAUDE_FALLBACK_MODELS)
        expect(mockFetch).not.toHaveBeenCalled()
        expect(getSettings).not.toHaveBeenCalled()
    })

    it('paginates /v1/models, filters retired models, keeps deprecated, parses dynamic effort tiers, and re-fetches on subsequent calls', async () => {
        const mockFetch = vi
            .fn()
            .mockResolvedValueOnce(
                mockJsonResponse(
                    200,
                    {
                        data: [
                            {
                                id: 'claude-opus-6-0',
                                display_name: 'Claude Opus 6',
                                lifecycle: 'active',
                                max_tokens: 48000,
                                capabilities: {
                                    thinking: {
                                        supported: true,
                                        types: { adaptive: { supported: true }, disabled: { supported: false } },
                                    },
                                    effort: {
                                        supported: true,
                                        low: { supported: true },
                                        high: { supported: true },
                                        ultra: { supported: true },
                                    },
                                },
                            },
                            {
                                id: 'claude-3-5-sonnet-20240620',
                                display_name: 'Retired Model',
                                lifecycle: 'retired',
                            },
                        ],
                        has_more: true,
                        last_id: 'claude-3-5-sonnet-20240620',
                    },
                    { omitOk: true } // simulates userscriptFetch omitting .ok
                )
            )
            .mockResolvedValueOnce(
                mockJsonResponse(200, {
                    data: [
                        {
                            id: 'claude-3-7-sonnet-20250219',
                            display_name: 'Claude 3.7 Sonnet',
                            lifecycle: 'deprecated',
                        },
                    ],
                    has_more: false,
                })
            )
        vi.mocked(getUniversalFetch).mockReturnValue(mockFetch as never)

        const models = await new Claude().listModels('sk-ant-key')
        expect(models.map((m) => m.id)).toEqual(['claude-opus-6-0', 'claude-3-7-sonnet-20250219'])
        expect(models[0].name).toBe('Claude Opus 6')
        expect(models[0].capabilities?.maxOutputTokens).toBe(48000)
        expect(models[0].capabilities?.thinking?.levels).toEqual(['low', 'high', 'ultra'])

        expect(mockFetch).toHaveBeenCalledTimes(2)
        expect(mockFetch.mock.calls[0][0]).toBe('https://api.anthropic.com/v1/models?limit=1000')
        expect(mockFetch.mock.calls[0][1].headers).toEqual({
            'x-api-key': 'sk-ant-key',
            'anthropic-version': '2023-06-01',
            'anthropic-dangerous-direct-browser-access': 'true',
        })
        expect(mockFetch.mock.calls[1][0]).toBe(
            'https://api.anthropic.com/v1/models?limit=1000&after_id=claude-3-5-sonnet-20240620'
        )
        expect(
            getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-ant-key', 'claude-opus-6-0')
                ?.thinking?.levels
        ).toEqual(['low', 'high', 'ultra'])

        // Sequential calls always re-fetch the latest list (no full list cache).
        mockFetch.mockResolvedValueOnce(mockJsonResponse(200, { data: [{ id: 'claude-opus-5-5' }], has_more: false }))
        const refreshed = await new Claude().listModels('sk-ant-key')
        expect(refreshed.map((m) => m.id)).toEqual(['claude-opus-5-5'])
        expect(mockFetch).toHaveBeenCalledTimes(3)
    })

    it('deduplicates concurrent listModels calls for the same endpoint and key', async () => {
        let resolveResp: ((resp: unknown) => void) | undefined
        let markStarted: (() => void) | undefined
        const fetchStarted = new Promise<void>((resolve) => {
            markStarted = resolve
        })
        const mockFetch = vi.fn(
            () =>
                new Promise((resolve) => {
                    resolveResp = resolve
                    markStarted?.()
                })
        )
        vi.mocked(getUniversalFetch).mockReturnValue(mockFetch as never)

        const p1 = new Claude().listModels('sk-ant-key')
        const p2 = new Claude().listModels('sk-ant-key')
        await fetchStarted
        resolveResp?.(mockJsonResponse(200, { data: [{ id: 'claude-opus-5-5' }], has_more: false }))

        const [m1, m2] = await Promise.all([p1, p2])
        expect(m1.map((m) => m.id)).toEqual(['claude-opus-5-5'])
        expect(m2.map((m) => m.id)).toEqual(['claude-opus-5-5'])
        expect(mockFetch).toHaveBeenCalledTimes(1)
    })

    it('normalizes saved proxy claudeAPIURL ending in /v1 without duplicating /v1/v1/models', async () => {
        const mockFetch = vi.fn().mockResolvedValueOnce(mockJsonResponse(200, { data: [{ id: 'claude-opus-5-5' }] }))
        vi.mocked(getUniversalFetch).mockReturnValue(mockFetch as never)
        vi.mocked(getSettings).mockResolvedValueOnce({
            claudeAPIKey: 'sk-proxy',
            claudeAPIURL: 'https://proxy.example.com/v1/',
            claudeAPIURLPath: '/v1/messages',
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
        } as any)

        await new Claude().listModels('sk-proxy')
        expect(mockFetch.mock.calls[0][0]).toBe('https://proxy.example.com/v1/models?limit=1000')
    })

    it.each([404, 405, 501])(
        'falls back to curated active models without overwriting cached capabilities when proxy returns HTTP %i',
        async (status) => {
            await saveModelCapabilities('Claude', 'https://api.anthropic.com', 'sk-proxy', {
                'claude-cached-model': { maxOutputTokens: 32000, thinking: { supported: false } },
            })
            const mockFetch = vi
                .fn()
                .mockResolvedValueOnce(mockJsonResponse(status, { error: { message: 'Not found' } }))
            vi.mocked(getUniversalFetch).mockReturnValue(mockFetch as never)

            const models = await new Claude().listModels('sk-proxy')
            expect(models).toEqual(CLAUDE_FALLBACK_MODELS)
            expect(
                getCachedModelCapabilitiesSync('Claude', 'https://api.anthropic.com', 'sk-proxy', 'claude-cached-model')
                    ?.maxOutputTokens
            ).toBe(32000)
        }
    )

    it('handles synchronous userscriptFetch resp.json() on both success and malformed error bodies', async () => {
        const mockFetch = vi
            .fn()
            .mockResolvedValueOnce({
                status: 200,
                statusText: 'OK',
                json: () => ({ data: [{ id: 'claude-opus-5-5', display_name: 'Claude Opus 5.5' }] }),
            })
            .mockResolvedValueOnce({
                status: 500,
                statusText: 'Internal Server Error',
                json: () => {
                    throw new SyntaxError('Unexpected token')
                },
            })
        vi.mocked(getUniversalFetch).mockReturnValue(mockFetch as never)

        const models = await new Claude().listModels('sk-userscript')
        expect(models.map((m) => m.id)).toEqual(['claude-opus-5-5'])

        await expect(new Claude().listModels('sk-userscript')).rejects.toThrow(
            'Could not load the model list (HTTP 500 Internal Server Error)'
        )
    })

    it.each([401, 403, 429, 500])('throws server error without caching on HTTP %i', async (status) => {
        const mockFetch = vi
            .fn()
            .mockResolvedValueOnce(mockJsonResponse(status, { error: { message: `Error ${status}` } }))
            .mockResolvedValueOnce(mockJsonResponse(200, { data: [{ id: 'claude-opus-5-5' }] }))
        vi.mocked(getUniversalFetch).mockReturnValue(mockFetch as never)

        await expect(new Claude().listModels('sk-ant-key')).rejects.toThrow(`Error ${status}`)
        expect((await new Claude().listModels('sk-ant-key')).map((m) => m.id)).toEqual(['claude-opus-5-5'])
        expect(mockFetch).toHaveBeenCalledTimes(2)
    })
})

describe('Claude sendMessage', () => {
    beforeEach(() => {
        vi.clearAllMocks()
        resetModelCacheForTests()
    })

    it.each(['claude-opus-5-5', 'claude-sonnet-5-5', 'claude-haiku-5-5', 'claude-opus-4-7'])(
        'sends mandatory adaptive payloads including xhigh/max for %s',
        async (model) => {
            // Toggle OFF -> lowest effort 'low' + max_tokens 16000
            expect((await send(model, { thinkingEnabled: false })).parsed).toEqual({
                model,
                stream: true,
                messages: MESSAGES,
                output_config: { effort: 'low' },
                max_tokens: 16000,
            })

            // Toggle ON across all 5 native tiers
            for (const [level, maxTokens] of [
                ['low', 32000],
                ['medium', 32000],
                ['high', 32000],
                ['xhigh', 64000],
                ['max', 64000],
            ] as const) {
                expect((await send(model, { thinkingEnabled: true, thinkingLevel: level })).parsed).toEqual({
                    model,
                    stream: true,
                    messages: MESSAGES,
                    thinking: { type: 'adaptive' },
                    output_config: { effort: level },
                    max_tokens: maxTokens,
                })
            }
        }
    )

    it.each(['claude-opus-4-7', 'claude-opus-4-8', 'claude-opus-5', 'claude-sonnet-5', 'claude-haiku-5-5'])(
        'never sends temperature: 0 for %s when thinking is off even if cached /v1/models reports disabled.supported: true',
        async (model) => {
            const mockFetch = vi.fn().mockResolvedValueOnce(
                mockJsonResponse(200, {
                    data: [
                        {
                            id: model,
                            max_tokens: 64000,
                            capabilities: {
                                thinking: {
                                    supported: true,
                                    types: {
                                        adaptive: { supported: true },
                                        disabled: { supported: true },
                                    },
                                },
                                effort: {
                                    supported: true,
                                    low: { supported: true },
                                    medium: { supported: true },
                                    high: { supported: true },
                                    xhigh: { supported: true },
                                    max: { supported: true },
                                },
                            },
                        },
                    ],
                })
            )
            vi.mocked(getUniversalFetch).mockReturnValue(mockFetch as never)
            vi.mocked(getSettings).mockResolvedValue({
                claudeAPIKey: 'test-api-key',
                claudeAPIModel: model,
                claudeAPIURL: 'https://api.anthropic.com',
                claudeAPIURLPath: '/v1/messages',
                claudeThinking: false,
                claudeThinkingLevel: 'medium',
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
            } as any)

            // Cache miss payload (default claudeThinking: false)
            const beforeCache = (await send(model)).parsed
            expect(beforeCache).toEqual({
                model,
                stream: true,
                messages: MESSAGES,
                output_config: { effort: 'low' },
                max_tokens: 16000,
            })

            // Populate cache with disabled.supported: true and verify cache-hit matches identically without temperature: 0
            await new Claude().listModels('test-api-key')
            const afterCache = (await send(model)).parsed
            expect(afterCache).toEqual(beforeCache)
            expect(afterCache).not.toHaveProperty('temperature')
        }
    )

    it('never sends temperature: 0 on 4.7+/5.x even if proxy reports thinking.supported: false', async () => {
        await saveModelCapabilities('Claude', 'https://api.anthropic.com', 'test-api-key', {
            'claude-opus-5': { thinking: { supported: false } },
        })
        const { parsed } = await send('claude-opus-5', { thinkingEnabled: false })
        expect(parsed).toEqual({
            model: 'claude-opus-5',
            stream: true,
            messages: MESSAGES,
            max_tokens: 4096,
        })
        expect(parsed).not.toHaveProperty('temperature')
    })

    it.each(['claude-opus-4-6', 'claude-sonnet-4-6'])(
        'supports disable + 4 adaptive tiers and clamps xhigh to high for %s',
        async (model) => {
            expect((await send(model, { thinkingEnabled: false })).parsed).toEqual({
                model,
                stream: true,
                messages: MESSAGES,
                temperature: 0,
                max_tokens: 4096,
            })

            expect((await send(model, { thinkingEnabled: true, thinkingLevel: 'max' })).parsed).toEqual({
                model,
                stream: true,
                messages: MESSAGES,
                thinking: { type: 'adaptive' },
                output_config: { effort: 'max' },
                max_tokens: 64000,
            })

            expect((await send(model, { thinkingEnabled: true, thinkingLevel: 'xhigh' })).parsed).toEqual({
                model,
                stream: true,
                messages: MESSAGES,
                thinking: { type: 'adaptive' },
                output_config: { effort: 'high' },
                max_tokens: 32000,
            })
        }
    )

    it.each([
        'claude-haiku-4-5-20251001',
        'claude-sonnet-4-20250514',
        'claude-3-7-sonnet-20250219',
        'my-claude-deployment',
    ])('uses legacy budget protocol and clamps higher levels to high for %s', async (model) => {
        expect((await send(model, { thinkingEnabled: false })).parsed).toEqual({
            model,
            stream: true,
            messages: MESSAGES,
            temperature: 0,
            max_tokens: 4096,
        })

        expect((await send(model, { thinkingEnabled: true, thinkingLevel: 'max' })).parsed).toEqual({
            model,
            stream: true,
            messages: MESSAGES,
            thinking: { type: 'enabled', budget_tokens: 20000 },
            max_tokens: 24096,
        })
    })

    it.each(['claude-3-5-sonnet-20241022', 'claude-3-5-haiku-20241022'])(
        'omits thinking parameters for non-thinking model %s even when enabled',
        async (model) => {
            expect((await send(model, { thinkingEnabled: true, thinkingLevel: 'high' })).parsed).toEqual({
                model,
                stream: true,
                messages: MESSAGES,
                temperature: 0,
                max_tokens: 4096,
            })
        }
    )

    it('uses cached dynamic capabilities and caps max_tokens without extra /v1/models calls', async () => {
        const mockFetch = vi.fn().mockResolvedValueOnce(
            mockJsonResponse(200, {
                data: [
                    {
                        id: 'claude-opus-6-0',
                        max_tokens: 48000,
                        capabilities: {
                            thinking: {
                                supported: true,
                                types: { adaptive: { supported: true }, disabled: { supported: false } },
                            },
                            effort: {
                                supported: true,
                                low: { supported: true },
                                high: { supported: true },
                                ultra: { supported: true },
                            },
                        },
                    },
                    {
                        id: 'claude-small-budget',
                        max_tokens: 4096,
                        capabilities: {
                            thinking: {
                                supported: true,
                                types: { enabled: { supported: true }, disabled: { supported: true } },
                            },
                        },
                    },
                    {
                        id: 'claude-tiny-budget',
                        max_tokens: 2048,
                        capabilities: {
                            thinking: {
                                supported: true,
                                types: { enabled: { supported: true }, disabled: { supported: true } },
                            },
                        },
                    },
                ],
            })
        )
        vi.mocked(getUniversalFetch).mockReturnValue(mockFetch as never)
        vi.mocked(getSettings).mockResolvedValue({
            claudeAPIKey: 'test-api-key',
            claudeAPIModel: 'claude-opus-6-0',
            claudeAPIURL: 'https://api.anthropic.com',
            claudeAPIURLPath: '/v1/messages',
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
        } as any)

        await new Claude().listModels('test-api-key')
        expect(mockFetch).toHaveBeenCalledTimes(1)

        // Dynamic 'ultra' tier passes through and caps max_tokens to cached 48000
        expect((await send('claude-opus-6-0', { thinkingEnabled: true, thinkingLevel: 'ultra' })).parsed).toEqual({
            model: 'claude-opus-6-0',
            stream: true,
            messages: MESSAGES,
            thinking: { type: 'adaptive' },
            output_config: { effort: 'ultra' },
            max_tokens: 48000,
        })

        // Budget mode clamps budget_tokens below maxOutputTokens (4096 -> 3072 < 4096)
        expect((await send('claude-small-budget', { thinkingEnabled: true, thinkingLevel: 'high' })).parsed).toEqual({
            model: 'claude-small-budget',
            stream: true,
            messages: MESSAGES,
            thinking: { type: 'enabled', budget_tokens: 3072 },
            max_tokens: 4096,
        })

        // Tiny maxOutputTokens (<= 2048) safely omits thinking instead of sending invalid budget_tokens >= max_tokens
        expect((await send('claude-tiny-budget', { thinkingEnabled: true, thinkingLevel: 'high' })).parsed).toEqual({
            model: 'claude-tiny-budget',
            stream: true,
            messages: MESSAGES,
            temperature: 0,
            max_tokens: 2048,
        })

        // Zero additional /v1/models calls during sendMessage hot path
        expect(mockFetch).toHaveBeenCalledTimes(1)
    })

    it('records model and thinking metadata in perf trace and forwards text deltas only', async () => {
        const { onMessage, onError, onFinished } = await send('claude-haiku-5-5', {
            thinkingEnabled: true,
            thinkingLevel: 'medium',
            events: [
                {
                    type: 'content_block_start',
                    index: 0,
                    content_block: { type: 'thinking', thinking: '', signature: '' },
                },
                { type: 'content_block_delta', index: 0, delta: { type: 'thinking_delta', thinking: 'A greeting.' } },
                { type: 'content_block_delta', index: 0, delta: { type: 'signature_delta', signature: 'opaque' } },
                { type: 'content_block_stop', index: 0 },
                { type: 'content_block_start', index: 1, content_block: { type: 'text', text: '' } },
                { type: 'content_block_delta', index: 1, delta: { type: 'text_delta', text: '' } },
                { type: 'content_block_delta', index: 1, delta: { type: 'text_delta', text: '你好' } },
                { type: 'content_block_stop', index: 1 },
                { type: 'message_stop' },
            ],
        })

        expect(setPerfMeta).toHaveBeenCalledWith('model', 'claude-haiku-5-5')
        expect(setPerfMeta).toHaveBeenCalledWith('thinking', 'adaptive:medium')
        expect(markPerf).toHaveBeenCalledWith('request')
        expect(vi.mocked(markPerf).mock.calls.filter((call) => call[0] === 'first-token')).toHaveLength(1)
        expect(onMessage.mock.calls).toEqual([[{ content: '你好', role: '' }]])
        expect(onError).not.toHaveBeenCalled()
        expect(onFinished).toHaveBeenCalledWith('stop')
    })

    it('normalizes empty claudeAPIURL to the default Anthropic endpoint for request URL and cache lookup', async () => {
        const mockFetch = vi.fn().mockResolvedValueOnce(
            mockJsonResponse(200, {
                data: [
                    {
                        id: 'claude-custom-no-think',
                        lifecycle: 'active',
                        capabilities: { thinking: { supported: false } },
                    },
                ],
                has_more: false,
            })
        )
        vi.mocked(getUniversalFetch).mockReturnValue(mockFetch as never)
        vi.mocked(getSettings).mockResolvedValue({
            claudeAPIKey: 'sk-ant-test',
            claudeAPIURL: '   ',
            claudeAPIURLPath: '/v1/messages',
            claudeAPIModel: 'claude-custom-no-think',
            claudeCustomModelName: '',
            claudeThinking: true,
            claudeThinkingLevel: 'high',
        } as never)

        await new Claude().listModels('sk-ant-test')

        let capturedUrl = ''
        let capturedBody = ''
        vi.mocked(fetchSSE).mockImplementationOnce(async (url, options) => {
            capturedUrl = url
            capturedBody = String(options.body ?? '')
        })
        await new Claude().sendMessage({
            rolePrompt: '',
            commandPrompt: 'hello',
            modelOverride: 'claude-custom-no-think',
            thinkingEnabled: true,
            thinkingLevel: 'high',
            onMessage: vi.fn(),
            onFinished: vi.fn(),
            onError: vi.fn(),
            signal: new AbortController().signal,
        })

        expect(capturedUrl).toBe('https://api.anthropic.com/v1/messages')
        expect(JSON.parse(capturedBody)).toEqual({
            model: 'claude-custom-no-think',
            stream: true,
            messages: [{ role: 'user', content: 'hello' }],
            temperature: 0,
            max_tokens: 4096,
        })
    })

    it('throws AbortError without calling fetchSSE or stamping perf trace when signal aborts during setup', async () => {
        const controller = new AbortController()
        vi.mocked(getSettings).mockImplementationOnce(async () => {
            controller.abort()
            return {
                claudeAPIKey: 'sk-ant-test',
                claudeAPIURL: 'https://api.anthropic.com',
                claudeAPIURLPath: '/v1/messages',
                claudeAPIModel: 'claude-opus-5-5',
                claudeCustomModelName: '',
                claudeThinking: false,
                claudeThinkingLevel: 'medium',
            } as never
        })

        await expect(
            new Claude().sendMessage({
                rolePrompt: '',
                commandPrompt: 'hello',
                onMessage: vi.fn(),
                onFinished: vi.fn(),
                onError: vi.fn(),
                signal: controller.signal,
            })
        ).rejects.toMatchObject({ name: 'AbortError' })
        expect(fetchSSE).not.toHaveBeenCalled()
        expect(setPerfMeta).not.toHaveBeenCalled()
        expect(markPerf).not.toHaveBeenCalled()
    })

    it('handles unset claudeAPIModel without throwing TypeError in getModel or sendMessage', async () => {
        vi.mocked(getSettings).mockResolvedValue({
            claudeAPIKey: 'sk-ant-test',
            claudeAPIURL: 'https://api.anthropic.com',
            claudeAPIURLPath: '/v1/messages',
            claudeAPIModel: undefined,
            claudeCustomModelName: undefined,
            claudeThinking: false,
            claudeThinkingLevel: 'medium',
        } as never)
        vi.mocked(fetchSSE).mockResolvedValueOnce(undefined)

        const engine = new Claude()
        expect(await engine.getModel()).toBe('')
        await expect(
            engine.sendMessage({
                rolePrompt: '',
                commandPrompt: 'hello',
                onMessage: vi.fn(),
                onFinished: vi.fn(),
                onError: vi.fn(),
                signal: new AbortController().signal,
            })
        ).resolves.toBeUndefined()
    })
})
