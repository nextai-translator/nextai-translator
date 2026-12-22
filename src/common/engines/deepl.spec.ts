/* eslint-disable camelcase */
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { IMessageRequest } from './interfaces'

const fetcher = vi.fn()

vi.mock('../universal-fetch', () => ({
    getUniversalFetch: () => fetcher,
}))

vi.mock('../utils', () => ({
    defaultDeepLAPIURL: 'https://api-free.deepl.com',
    getSettings: vi.fn(),
}))

import { getSettings } from '../utils'
import { DeepL, deepLTargetLanguage } from './deepl'

const jsonResponse = (status: number, body: unknown) => ({
    ok: status >= 200 && status < 300,
    status,
    statusText: status === 200 ? 'OK' : 'Error',
    json: async () => body,
})

function createRequest(overrides: Partial<IMessageRequest> = {}): IMessageRequest {
    return {
        rolePrompt: '',
        commandPrompt: '',
        targetLang: 'zh-Hans',
        text: 'Hello, world!',
        isTranslation: true,
        onMessage: vi.fn().mockResolvedValue(undefined),
        onError: vi.fn(),
        onFinished: vi.fn(),
        onStatusCode: vi.fn(),
        signal: new AbortController().signal,
        ...overrides,
    }
}

describe('DeepL target languages', () => {
    it.each([
        ['en', 'EN-US'],
        ['en-GB', 'EN-GB'],
        ['en-CA', 'EN-US'],
        ['pt', 'PT-BR'],
        ['ko-banmal', 'KO'],
        ['zh-Hans', 'ZH-HANS'],
        ['zh-Hant', 'ZH-HANT'],
        ['he', 'HE'],
        ['vi', 'VI'],
    ] as const)('maps %s to %s', (input, expected) => {
        expect(deepLTargetLanguage(input)).toBe(expected)
    })

    it('rejects unsupported languages instead of sending an invalid request', async () => {
        await expect(new DeepL().sendMessage(createRequest({ targetLang: 'yue' }))).rejects.toThrow(
            'DeepL does not support the target language "yue".'
        )
        expect(fetcher).not.toHaveBeenCalled()
    })
})

describe('DeepL engine', () => {
    beforeEach(() => {
        fetcher.mockReset()
        vi.mocked(getSettings).mockReset()
        vi.mocked(getSettings).mockResolvedValue({
            deeplAPIKey: 'test-key',
            deeplAPIURL: 'https://api-free.deepl.com',
        } as never)
    })

    it('lists a single translation engine only when a key is available', async () => {
        expect(await new DeepL().listModels(undefined)).toEqual([])
        expect(await new DeepL().listModels('key')).toEqual([{ id: 'Translator', name: 'Translator' }])
        expect(await new DeepL().getModel()).toBe('Translator')
    })

    it('sends the source text and target language with DeepL authentication', async () => {
        fetcher.mockResolvedValue(jsonResponse(200, { translations: [{ text: '你好，世界！' }] }))
        const req = createRequest()

        await new DeepL().sendMessage(req)

        expect(fetcher).toHaveBeenCalledTimes(1)
        const [url, options] = fetcher.mock.calls[0]
        expect(url).toBe('https://api-free.deepl.com/v2/translate')
        expect(options).toMatchObject({
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                'Authorization': 'DeepL-Auth-Key test-key',
            },
            body: JSON.stringify({ text: ['Hello, world!'], target_lang: 'ZH-HANS' }),
            signal: req.signal,
        })
        expect(req.onStatusCode).toHaveBeenCalledWith(200)
        expect(req.onMessage).toHaveBeenCalledWith({
            content: '你好，世界！',
            role: 'assistant',
            isFullText: true,
        })
        expect(req.onFinished).toHaveBeenCalledWith('stop')
        expect(req.onError).not.toHaveBeenCalled()
    })

    it('supports the Pro endpoint and strips trailing slashes', async () => {
        vi.mocked(getSettings).mockResolvedValue({
            deeplAPIKey: 'pro-key',
            deeplAPIURL: 'https://api.deepl.com/',
        } as never)
        fetcher.mockResolvedValue(jsonResponse(200, { translations: [{ text: 'Bonjour' }] }))

        await new DeepL().sendMessage(createRequest({ targetLang: 'fr' }))

        expect(fetcher.mock.calls[0][0]).toBe('https://api.deepl.com/v2/translate')
        expect(JSON.parse(fetcher.mock.calls[0][1].body)).toEqual({
            text: ['Hello, world!'],
            target_lang: 'FR',
        })
    })

    it('uses the Free endpoint when the saved URL is blank', async () => {
        vi.mocked(getSettings).mockResolvedValue({ deeplAPIKey: 'key', deeplAPIURL: ' ' } as never)
        fetcher.mockResolvedValue(jsonResponse(200, { translations: [{ text: 'Hallo' }] }))

        await new DeepL().sendMessage(createRequest({ targetLang: 'de' }))

        expect(fetcher.mock.calls[0][0]).toBe('https://api-free.deepl.com/v2/translate')
    })

    it('surfaces API errors and reports the HTTP status', async () => {
        fetcher.mockResolvedValue(jsonResponse(403, { message: 'Authorization failed.' }))
        const req = createRequest()

        await expect(new DeepL().sendMessage(req)).rejects.toThrow('Authorization failed.')

        expect(req.onStatusCode).toHaveBeenCalledWith(403)
        expect(req.onMessage).not.toHaveBeenCalled()
        expect(req.onFinished).not.toHaveBeenCalled()
    })

    it('rejects malformed success responses', async () => {
        fetcher.mockResolvedValue(jsonResponse(200, { translations: [] }))

        await expect(new DeepL().sendMessage(createRequest())).rejects.toThrow('DeepL API returned no translation.')
    })

    it('requires an API key', async () => {
        vi.mocked(getSettings).mockResolvedValue({ deeplAPIKey: '', deeplAPIURL: '' } as never)

        await expect(new DeepL().sendMessage(createRequest())).rejects.toThrow('DeepL API key is required.')
        expect(fetcher).not.toHaveBeenCalled()
    })

    it('rejects non-translation actions instead of treating DeepL as a general LLM', async () => {
        await expect(new DeepL().sendMessage(createRequest({ isTranslation: false }))).rejects.toThrow(
            'DeepL only supports the Translate action.'
        )
        expect(fetcher).not.toHaveBeenCalled()
    })
})
