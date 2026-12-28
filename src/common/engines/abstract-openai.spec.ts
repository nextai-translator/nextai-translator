import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AbstractOpenAI, joinAPIURL } from './abstract-openai'
import { Ollama } from './ollama'
import { IMessageRequest } from './interfaces'
import { fetchSSE, getSettings } from '../utils'
import { beginPerfTrace, finishPerfTrace } from '../perf'

vi.mock('../utils', () => {
    return {
        defaultAPIURL: 'https://api.openai.com',
        defaultAPIURLPath: '/v1/chat/completions',
        fetchSSE: vi.fn(),
        getSettings: vi.fn().mockResolvedValue({ noModelsAPISupport: false }),
    }
})

class TestOpenAIEngine extends AbstractOpenAI {
    constructor(
        private readonly model: string,
        private readonly apiURL = 'https://api.openai.com',
        private readonly apiURLPath = '/v1/chat/completions'
    ) {
        super()
    }

    async getAPIModel(): Promise<string> {
        return this.model
    }

    async getAPIKey(): Promise<string> {
        return 'test-api-key'
    }

    async getAPIURL(): Promise<string> {
        return this.apiURL
    }

    async getAPIURLPath(): Promise<string> {
        return this.apiURLPath
    }
}

interface MockFetchSSEOptions {
    body?: BodyInit | null
    onMessage: (data: string) => Promise<void>
}

function createMessageRequest() {
    const onMessage = vi.fn().mockResolvedValue(undefined)
    const onError = vi.fn()
    const onFinished = vi.fn()
    const req: IMessageRequest = {
        rolePrompt: 'You are a translator',
        commandPrompt: 'Translate hello to Chinese',
        onMessage,
        onError,
        onFinished,
        signal: new AbortController().signal,
    }

    return {
        req,
        onMessage,
        onError,
        onFinished,
    }
}

describe('AbstractOpenAI', () => {
    beforeEach(() => {
        vi.clearAllMocks()
    })

    it('routes GPT-5 models on official endpoint to Responses API and parses response deltas', async () => {
        const engine = new TestOpenAIEngine('gpt-5')
        const { req, onMessage, onFinished } = createMessageRequest()

        vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
            expect(input).toBe('https://api.openai.com/v1/responses')
            expect(typeof options.body).toBe('string')
            const payload = JSON.parse(options.body as string)
            expect(payload.model).toBe('gpt-5')
            expect(payload.stream).toBe(true)
            expect(payload.reasoning).toEqual({ effort: 'minimal' })
            expect(payload.reasoning_effort).toBeUndefined()
            expect(payload.input).toBe('Translate hello to Chinese')
            expect(payload.instructions).toBe('You are a translator')
            expect(payload.messages).toBeUndefined()

            await options.onMessage(JSON.stringify({ type: 'response.output_text.delta', delta: '你好' }))
            await options.onMessage(JSON.stringify({ type: 'response.completed', response: {} }))
        })

        await engine.sendMessage(req)

        expect(onMessage).toHaveBeenCalledWith({ content: '你好', role: 'assistant' })
        expect(onFinished).toHaveBeenCalledWith('stop')
    })

    it('does not duplicate /v1 when the API URL already ends with it', async () => {
        expect(joinAPIURL('http://localhost:8000/v1', '/v1/models')).toBe('http://localhost:8000/v1/models')
        expect(joinAPIURL('http://localhost:8000/v1/', '/v1/chat/completions')).toBe(
            'http://localhost:8000/v1/chat/completions'
        )
        expect(joinAPIURL('http://localhost:8000', '/v1/chat/completions')).toBe(
            'http://localhost:8000/v1/chat/completions'
        )
        expect(joinAPIURL('https://api.groq.com', '/openai/v1/chat/completions')).toBe(
            'https://api.groq.com/openai/v1/chat/completions'
        )

        const engine = new TestOpenAIEngine('local-model', 'http://localhost:8000/v1')
        const { req } = createMessageRequest()
        vi.mocked(fetchSSE).mockImplementationOnce(async (input: string) => {
            expect(input).toBe('http://localhost:8000/v1/chat/completions')
        })
        await engine.sendMessage(req)
        expect(fetchSSE).toHaveBeenCalledTimes(1)
    })

    it('keeps chat completions behavior for GPT-4 models', async () => {
        const engine = new TestOpenAIEngine('gpt-4')
        const { req, onMessage, onFinished } = createMessageRequest()

        vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
            expect(input).toBe('https://api.openai.com/v1/chat/completions')
            expect(typeof options.body).toBe('string')
            const payload = JSON.parse(options.body as string)
            expect(payload.model).toBe('gpt-4')
            expect(payload.messages).toEqual([
                {
                    role: 'user',
                    content: 'You are a translator\n\nTranslate hello to Chinese',
                },
            ])
            expect(payload.temperature).toBe(0)

            await options.onMessage(
                JSON.stringify({
                    choices: [{ delta: { content: '你好', role: 'assistant' } }],
                })
            )
            await options.onMessage(
                JSON.stringify({
                    // eslint-disable-next-line camelcase
                    choices: [{ delta: {}, finish_reason: 'stop' }],
                })
            )
        })

        await engine.sendMessage(req)

        expect(onMessage).toHaveBeenCalledWith({ content: '你好', role: 'assistant' })
        expect(onFinished).toHaveBeenCalledWith('stop')
    })

    it('emits the final text segment when content and finish_reason arrive together in one chunk', async () => {
        const engine = new TestOpenAIEngine('gpt-4')
        const { req, onMessage, onFinished } = createMessageRequest()

        vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
            expect(input).toBe('https://api.openai.com/v1/chat/completions')

            // OpenRouter forwarding Gemini emits the last text segment together
            // with finish_reason in the same SSE chunk instead of sending an
            // empty delta on a trailing chunk like the OpenAI API does. The
            // content must still be emitted and must not be dropped.
            await options.onMessage(
                JSON.stringify({
                    // eslint-disable-next-line camelcase
                    choices: [{ delta: { content: '最后一段', role: 'assistant' }, finish_reason: 'stop' }],
                })
            )
        })

        await engine.sendMessage(req)

        expect(onMessage).toHaveBeenCalledWith({ content: '最后一段', role: 'assistant' })
        expect(onFinished).toHaveBeenCalledWith('stop')
    })

    it('does not send reasoning_effort for GPT-5 code models', async () => {
        const engine = new TestOpenAIEngine('gpt-5-code')
        const { req } = createMessageRequest()

        vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
            expect(input).toBe('https://api.openai.com/v1/responses')
            const payload = JSON.parse(options.body as string)
            expect(payload.model).toBe('gpt-5-code')
            expect(payload.stream).toBe(true)
            expect(payload.reasoning_effort).toBeUndefined()
            expect(payload.reasoning).toBeUndefined()

            await options.onMessage(JSON.stringify({ type: 'response.completed', response: {} }))
        })

        await engine.sendMessage(req)
    })

    it('does not send reasoning_effort for GPT-5 mini code models', async () => {
        const engine = new TestOpenAIEngine('gpt-5-mini-code')
        const { req } = createMessageRequest()

        vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
            expect(input).toBe('https://api.openai.com/v1/responses')
            const payload = JSON.parse(options.body as string)
            expect(payload.model).toBe('gpt-5-mini-code')
            expect(payload.reasoning_effort).toBeUndefined()
            expect(payload.reasoning).toBeUndefined()

            await options.onMessage(JSON.stringify({ type: 'response.completed', response: {} }))
        })

        await engine.sendMessage(req)
    })

    it('sends reasoning effort low for GPT-5 pro models via Responses API', async () => {
        const engine = new TestOpenAIEngine('gpt-5-pro')
        const { req } = createMessageRequest()

        vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
            expect(input).toBe('https://api.openai.com/v1/responses')
            const payload = JSON.parse(options.body as string)
            expect(payload.model).toBe('gpt-5-pro')
            expect(payload.stream).toBe(true)
            expect(payload.reasoning).toEqual({ effort: 'low' })
            expect(payload.reasoning_effort).toBeUndefined()

            await options.onMessage(JSON.stringify({ type: 'response.completed', response: {} }))
        })

        await engine.sendMessage(req)
    })

    it('sends reasoning effort low for GPT-5 mini pro models via Responses API', async () => {
        const engine = new TestOpenAIEngine('gpt-5-mini-pro')
        const { req } = createMessageRequest()

        vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
            expect(input).toBe('https://api.openai.com/v1/responses')
            const payload = JSON.parse(options.body as string)
            expect(payload.model).toBe('gpt-5-mini-pro')
            expect(payload.reasoning).toEqual({ effort: 'low' })
            expect(payload.reasoning_effort).toBeUndefined()

            await options.onMessage(JSON.stringify({ type: 'response.completed', response: {} }))
        })

        await engine.sendMessage(req)
    })

    it('does not send reasoning_effort for GPT-5 chat models', async () => {
        const engine = new TestOpenAIEngine('gpt-5-chat')
        const { req } = createMessageRequest()

        vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
            expect(input).toBe('https://api.openai.com/v1/responses')
            const payload = JSON.parse(options.body as string)
            expect(payload.model).toBe('gpt-5-chat')
            expect(payload.stream).toBe(true)
            expect(payload.reasoning_effort).toBeUndefined()
            expect(payload.reasoning).toBeUndefined()

            await options.onMessage(JSON.stringify({ type: 'response.completed', response: {} }))
        })

        await engine.sendMessage(req)
    })

    // Regression tests for #1853: reasoning_effort 'minimal' only exists on
    // the undotted gpt-5 series; dotted successors (gpt-5.1, gpt-5.6, ...)
    // must never receive it.
    describe("reasoning_effort 'minimal' gating", () => {
        it('sends minimal reasoning effort for GPT-5 nano via Responses API', async () => {
            const engine = new TestOpenAIEngine('gpt-5-nano')
            const { req } = createMessageRequest()

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                expect(input).toBe('https://api.openai.com/v1/responses')
                const payload = JSON.parse(options.body as string)
                expect(payload.model).toBe('gpt-5-nano')
                expect(payload.reasoning).toEqual({ effort: 'minimal' })

                await options.onMessage(JSON.stringify({ type: 'response.completed', response: {} }))
            })

            await engine.sendMessage(req)
            expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
        })

        it.each(['gpt-5.6', 'gpt-5.10'])('does not send minimal reasoning effort for %s', async (model) => {
            vi.mocked(getSettings).mockResolvedValueOnce({ thinkingEnabled: true } as never)
            const engine = new TestOpenAIEngine(model)
            const { req } = createMessageRequest()

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                const payload = JSON.parse(options.body as string)
                expect(payload.model).toBe(model)
                expect(payload.reasoning_effort).toBeUndefined()
                expect(payload.reasoning).toBeUndefined()

                await options.onMessage(JSON.stringify({ type: 'response.completed', response: {} }))
            })

            await engine.sendMessage(req)
            expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
        })

        it('does not send minimal reasoning effort for gpt-5.0 either', async () => {
            vi.mocked(getSettings).mockResolvedValueOnce({ thinkingEnabled: true } as never)
            const engine = new TestOpenAIEngine('gpt-5.0')
            const { req } = createMessageRequest()

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                const payload = JSON.parse(options.body as string)
                expect(payload.model).toBe('gpt-5.0')
                expect(payload.reasoning_effort).toBeUndefined()
                expect(payload.reasoning).toBeUndefined()

                await options.onMessage(JSON.stringify({ type: 'response.completed', response: {} }))
            })

            await engine.sendMessage(req)
            expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
        })
    })

    describe('modelOverride', () => {
        it('should use modelOverride instead of getAPIModel when provided', async () => {
            const engine = new TestOpenAIEngine('gpt-4o')
            const { req } = createMessageRequest()
            req.modelOverride = 'gpt-3.5-turbo'

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                const body = JSON.parse(options.body as string)
                expect(body.model).toBe('gpt-3.5-turbo')
                await options.onMessage(
                    JSON.stringify({
                        // eslint-disable-next-line camelcase
                        choices: [{ delta: { content: 'hi' }, finish_reason: null }],
                    })
                )
                await options.onMessage(
                    JSON.stringify({
                        // eslint-disable-next-line camelcase
                        choices: [{ delta: {}, finish_reason: 'stop' }],
                    })
                )
            })

            await engine.sendMessage(req)
            expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
        })

        it('should use getAPIModel when modelOverride is not provided', async () => {
            const engine = new TestOpenAIEngine('gpt-4o')
            const { req } = createMessageRequest()

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                const body = JSON.parse(options.body as string)
                expect(body.model).toBe('gpt-4o')
                await options.onMessage(
                    JSON.stringify({
                        // eslint-disable-next-line camelcase
                        choices: [{ delta: {}, finish_reason: 'stop' }],
                    })
                )
            })

            await engine.sendMessage(req)
            expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
        })

        it('should ignore empty string modelOverride and use getAPIModel', async () => {
            const engine = new TestOpenAIEngine('gpt-4o')
            const { req } = createMessageRequest()
            req.modelOverride = ''

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                const body = JSON.parse(options.body as string)
                expect(body.model).toBe('gpt-4o')
                await options.onMessage(
                    JSON.stringify({
                        // eslint-disable-next-line camelcase
                        choices: [{ delta: {}, finish_reason: 'stop' }],
                    })
                )
            })

            await engine.sendMessage(req)
            expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
        })

        it('should apply correct request params for overridden model', async () => {
            // Engine is configured with gpt-4o, but override to o1
            // o1 is routed to Responses API, so reasoning_effort becomes reasoning.effort
            const engine = new TestOpenAIEngine('gpt-4o')
            const { req } = createMessageRequest()
            req.modelOverride = 'o1'

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                expect(input).toBe('https://api.openai.com/v1/responses')
                const body = JSON.parse(options.body as string)
                expect(body.model).toBe('o1')
                // o-series reasoning_effort is transformed to reasoning.effort for Responses API
                expect(body.reasoning).toEqual({ effort: 'low' })
                expect(body.reasoning_effort).toBeUndefined()
                expect(body.temperature).toBeUndefined()
                await options.onMessage(JSON.stringify({ type: 'response.completed', response: {} }))
            })

            await engine.sendMessage(req)
        })
    })

    describe('thinkingEnabled reasoning_effort gating', () => {
        it('does not inject reasoning_effort:none for non-OpenAI providers (e.g. DeepSeek)', async () => {
            // Regression test for #1879: `reasoning_effort: 'none'` is only valid for OpenAI
            // GPT-5.1+ models. Other providers (DeepSeek, etc.) reject it.
            vi.mocked(getSettings).mockResolvedValueOnce({ thinkingEnabled: false } as never)
            const engine = new TestOpenAIEngine('deepseek-chat', 'https://api.deepseek.com', '/v1/chat/completions')
            const { req } = createMessageRequest()

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                const payload = JSON.parse(options.body as string)
                expect(payload.model).toBe('deepseek-chat')
                expect(payload.reasoning_effort).toBeUndefined()
                await options.onMessage(
                    JSON.stringify({
                        // eslint-disable-next-line camelcase
                        choices: [{ delta: {}, finish_reason: 'stop' }],
                    })
                )
            })

            await engine.sendMessage(req)
            expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
        })

        it('injects reasoning_effort:none for GPT-5.1+ when thinking is disabled', async () => {
            vi.mocked(getSettings).mockResolvedValueOnce({ thinkingEnabled: false } as never)
            const engine = new TestOpenAIEngine('gpt-5.1', 'https://example.com', '/v1/chat/completions')
            const { req } = createMessageRequest()

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                const payload = JSON.parse(options.body as string)
                expect(payload.model).toBe('gpt-5.1')
                expect(payload.reasoning_effort).toBe('none')
                await options.onMessage(
                    JSON.stringify({
                        // eslint-disable-next-line camelcase
                        choices: [{ delta: {}, finish_reason: 'stop' }],
                    })
                )
            })

            await engine.sendMessage(req)
            expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
        })

        it.each(['gpt-6-luna', 'gpt-6.1-terra'])(
            'turns reasoning off for %s on the OpenAI API when thinking is disabled (#1963)',
            async (model) => {
                vi.mocked(getSettings).mockResolvedValueOnce({ thinkingEnabled: false } as never)
                const engine = new TestOpenAIEngine(model)
                const { req } = createMessageRequest()

                vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                    expect(input).toBe('https://api.openai.com/v1/responses')
                    const payload = JSON.parse(options.body as string)
                    expect(payload.model).toBe(model)
                    expect(payload.reasoning).toEqual({ effort: 'none' })
                    expect(payload.reasoning_effort).toBeUndefined()
                    expect(payload.temperature).toBeUndefined()
                    await options.onMessage(JSON.stringify({ type: 'response.completed', response: {} }))
                })

                await engine.sendMessage(req)
                expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
            }
        )

        it('leaves gpt-6-luna at its default effort when thinking is enabled', async () => {
            vi.mocked(getSettings).mockResolvedValueOnce({ thinkingEnabled: true } as never)
            const engine = new TestOpenAIEngine('gpt-6-luna')
            const { req } = createMessageRequest()

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                const payload = JSON.parse(options.body as string)
                expect(payload.reasoning).toBeUndefined()
                expect(payload.reasoning_effort).toBeUndefined()
                await options.onMessage(JSON.stringify({ type: 'response.completed', response: {} }))
            })

            await engine.sendMessage(req)
            expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
        })

        it('does not inject reasoning_effort:none for GPT-5.1+ when thinking is enabled', async () => {
            vi.mocked(getSettings).mockResolvedValueOnce({ thinkingEnabled: true } as never)
            const engine = new TestOpenAIEngine('gpt-5.1', 'https://example.com', '/v1/chat/completions')
            const { req } = createMessageRequest()

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                const payload = JSON.parse(options.body as string)
                expect(payload.reasoning_effort).toBeUndefined()
                await options.onMessage(
                    JSON.stringify({
                        // eslint-disable-next-line camelcase
                        choices: [{ delta: {}, finish_reason: 'stop' }],
                    })
                )
            })

            await engine.sendMessage(req)
            expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
        })

        it('injects reasoning_effort:none for Ollama so thinking can be disabled (#1881)', async () => {
            // Regression test for #1881: Ollama / LM Studio servers honor `reasoning_effort: 'none'`
            // to turn off thinking on hybrid models like Qwen3, so the Ollama engine must keep
            // sending it even though the conservative base default only allows GPT-5.1+.
            vi.mocked(getSettings).mockResolvedValue({
                thinkingEnabled: false,
                ollamaAPIURL: 'http://localhost:11434',
                ollamaAPIModel: 'qwen3',
                ollamaModelLifetimeInMemory: '5m',
            } as never)
            const engine = new Ollama()
            const { req } = createMessageRequest()

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                expect(input).toBe('http://localhost:11434/v1/chat/completions')
                const payload = JSON.parse(options.body as string)
                expect(payload.model).toBe('qwen3')
                expect(payload.reasoning_effort).toBe('none')
                await options.onMessage(
                    JSON.stringify({
                        // eslint-disable-next-line camelcase
                        choices: [{ delta: {}, finish_reason: 'stop' }],
                    })
                )
            })

            await engine.sendMessage(req)
            expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
        })

        it('sends the per-action model instead of the saved Ollama model', async () => {
            // Action Model is passed as modelOverride. Ollama's request body
            // used to ignore it and keep settings.ollamaAPIModel.
            vi.mocked(getSettings).mockResolvedValue({
                thinkingEnabled: false,
                ollamaAPIURL: 'http://localhost:11434',
                ollamaAPIModel: 'llama2',
                ollamaModelLifetimeInMemory: '5m',
            } as never)
            const engine = new Ollama()
            const { req } = createMessageRequest()
            req.modelOverride = 'qwen3'

            vi.mocked(fetchSSE).mockImplementationOnce(async (input: string, options: MockFetchSSEOptions) => {
                expect(input).toBe('http://localhost:11434/v1/chat/completions')
                const payload = JSON.parse(options.body as string)
                expect(payload.model).toBe('qwen3')
                expect(payload.keep_alive).toBe('5m')
                await options.onMessage(
                    JSON.stringify({
                        // eslint-disable-next-line camelcase
                        choices: [{ delta: {}, finish_reason: 'stop' }],
                    })
                )
            })

            await engine.sendMessage(req)
            expect(vi.mocked(fetchSSE)).toHaveBeenCalled()
        })
    })

    it('leaves the perf trace alone when aborted during the request setup', async () => {
        vi.mocked(getSettings).mockResolvedValue({} as never)
        const engine = new TestOpenAIEngine('gpt-4o')
        const { req } = createMessageRequest()
        const controller = new AbortController()
        controller.abort()
        const trace = beginPerfTrace('translate')

        await expect(engine.sendMessage({ ...req, signal: controller.signal })).rejects.toMatchObject({
            name: 'AbortError',
        })
        expect(trace.hasMark('request')).toBe(false)
        expect(fetchSSE).not.toHaveBeenCalled()
        finishPerfTrace('test', { silent: true })
    })
})
