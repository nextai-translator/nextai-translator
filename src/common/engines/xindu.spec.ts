import { beforeEach, describe, expect, it, vi } from 'vitest'
import { getUniversalFetch } from '../universal-fetch'
import { fetchSSE, getSettings } from '../utils'
import { Xindu } from './xindu'

vi.mock('../utils', () => ({
    defaultAPIURL: 'https://api.openai.com',
    defaultAPIURLPath: '/v1/chat/completions',
    fetchSSE: vi.fn(),
    getSettings: vi.fn(),
}))
vi.mock('../universal-fetch', () => ({ getUniversalFetch: vi.fn() }))

function request(modelOverride?: string) {
    return {
        modelOverride,
        rolePrompt: 'Translate to English.',
        commandPrompt: '你好',
        onMessage: vi.fn().mockResolvedValue(undefined),
        onError: vi.fn(),
        onFinished: vi.fn(),
        signal: new AbortController().signal,
    }
}

describe('Xindu', () => {
    beforeEach(() => {
        vi.clearAllMocks()
        vi.mocked(getSettings).mockResolvedValue({
            xinduAPIKey: ' saved-key ',
            xinduAPIModel: 'gpt-6.3-astra',
            noModelsAPISupport: true,
        } as never)
    })

    it('uses the entered key for discovery even when OpenAI model discovery is disabled', async () => {
        const fetcher = vi.fn().mockResolvedValue({
            ok: true,
            json: async () => ({ data: [{ id: 'gemini-4-argon' }, { id: 'claude-opus-5-6' }] }),
        })
        vi.mocked(getUniversalFetch).mockReturnValue(fetcher)
        await expect(new Xindu().listModels(' draft-key ')).resolves.toEqual([
            { id: 'gemini-4-argon', name: 'gemini-4-argon' },
            { id: 'claude-opus-5-6', name: 'claude-opus-5-6' },
        ])
        expect(fetcher).toHaveBeenCalledWith('https://xindu.xyz/v1/models', {
            method: 'GET',
            headers: { Authorization: 'Bearer draft-key' },
        })
    })

    it('makes no request for a cleared key and never falls back to OpenAI credentials', async () => {
        const engine = new Xindu()
        await expect(engine.listModels('')).resolves.toEqual([])
        await expect(engine.listModels('  ')).resolves.toEqual([])
        await expect(engine.listModels(undefined)).resolves.toEqual([])
        expect(getUniversalFetch).not.toHaveBeenCalled()
        vi.mocked(getSettings).mockResolvedValue({ apiKeys: 'other-key', xinduAPIKey: ' ' } as never)
        await expect(engine.sendMessage(request())).rejects.toThrow('Xindu API Key is required')
        expect(fetchSSE).not.toHaveBeenCalled()
    })

    it('streams Astra through Responses with the saved Xindu key', async () => {
        const req = request()
        vi.mocked(fetchSSE).mockImplementationOnce(async (url, options) => {
            expect(url).toBe('https://xindu.xyz/v1/responses')
            expect(options.headers).toMatchObject({ Authorization: 'Bearer saved-key' })
            const body = JSON.parse(options.body as string)
            expect(body).toMatchObject({
                model: 'gpt-6.3-astra',
                input: req.commandPrompt,
                instructions: req.rolePrompt,
                stream: true,
            })
            expect(body.messages).toBeUndefined()
            await options.onMessage(JSON.stringify({ type: 'response.output_text.delta', delta: 'Hello' }))
            await options.onMessage(JSON.stringify({ type: 'response.completed' }))
        })
        await new Xindu().sendMessage(req)
        expect(req.onMessage).toHaveBeenCalledWith({ content: 'Hello', role: 'assistant' })
        expect(req.onFinished).toHaveBeenCalledWith('stop')
    })

    it.each(['claude-opus-5-6', 'gemini-4-argon'])(
        'uses Chat Completions for an action override of %s',
        async (model) => {
            vi.mocked(fetchSSE).mockImplementationOnce(async (url, options) => {
                expect(url).toBe('https://xindu.xyz/v1/chat/completions')
                const body = JSON.parse(options.body as string)
                expect(body.model).toBe(model)
                expect(body.messages).toEqual([{ role: 'user', content: 'Translate to English.\n\n你好' }])
                expect(body.input).toBeUndefined()
                await options.onMessage('[DONE]')
            })
            const req = request(model)
            await new Xindu().sendMessage(req)
            expect(req.onFinished).toHaveBeenCalledWith('stop')
        }
    )
})
