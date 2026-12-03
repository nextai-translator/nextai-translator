import { beforeEach, describe, expect, it, vi } from 'vitest'
import { Morse } from './morse'
import { getSettings } from '../utils'
import { getUniversalFetch } from '../universal-fetch'

vi.mock('../utils', () => {
    return {
        getSettings: vi.fn(),
    }
})

vi.mock('../universal-fetch', () => {
    return {
        getUniversalFetch: vi.fn(),
    }
})

const mockedGetSettings = vi.mocked(getSettings)
const mockedGetUniversalFetch = vi.mocked(getUniversalFetch)

function mockSettings(overrides: Record<string, unknown> = {}) {
    mockedGetSettings.mockResolvedValue({
        morseAPIKey: 'sk-test-key',
        morseAPIModel: 'z-ai/glm-5.3-uncensored',
        ...overrides,
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as any)
}

describe('Morse', () => {
    beforeEach(() => {
        vi.clearAllMocks()
    })

    it('uses the hosted endpoint and reads key and model from settings', async () => {
        mockSettings()
        const engine = new Morse()
        expect(await engine.getAPIURL()).toBe('https://inference.trymorse.ai')
        expect(await engine.getAPIKey()).toBe('sk-test-key')
        expect(await engine.getAPIModel()).toBe('z-ai/glm-5.3-uncensored')
        expect(await engine.getAPIURLPath()).toBe('/v1/chat/completions')
    })

    it('lists models from /v1/models with the bearer key and uses their labels', async () => {
        mockSettings()
        const fetcher = vi.fn().mockResolvedValue({
            status: 200,
            json: async () => ({
                data: [
                    { id: 'z-ai/glm-5.3-uncensored', label: 'GLM 5.3 Uncensored' },
                    { id: 'google/gemma-4-26b-a4b-uncensored' },
                ],
            }),
        })
        mockedGetUniversalFetch.mockReturnValue(fetcher)

        const engine = new Morse()
        const models = await engine.listModels(undefined)

        expect(fetcher).toHaveBeenCalledWith(
            'https://inference.trymorse.ai/v1/models',
            expect.objectContaining({
                method: 'GET',
                headers: expect.objectContaining({ Authorization: 'Bearer sk-test-key' }),
            })
        )
        expect(models).toEqual([
            { id: 'z-ai/glm-5.3-uncensored', name: 'GLM 5.3 Uncensored' },
            { id: 'google/gemma-4-26b-a4b-uncensored', name: 'google/gemma-4-26b-a4b-uncensored' },
        ])
    })

    it('lists models before a key is configured', async () => {
        mockSettings({ morseAPIKey: '' })
        const fetcher = vi.fn().mockResolvedValue({
            status: 200,
            json: async () => ({ data: [] }),
        })
        mockedGetUniversalFetch.mockReturnValue(fetcher)

        const engine = new Morse()
        await engine.listModels(undefined)

        const headers = fetcher.mock.calls[0][1].headers
        expect(headers.Authorization).toBeUndefined()
    })

    it('throws a clear error on an invalid key', async () => {
        mockSettings()
        const fetcher = vi.fn().mockResolvedValue({ status: 401, statusText: 'Unauthorized' })
        mockedGetUniversalFetch.mockReturnValue(fetcher)

        const engine = new Morse()
        await expect(engine.listModels(undefined)).rejects.toThrow('Invalid API key')
    })
})
