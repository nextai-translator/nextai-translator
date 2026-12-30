import { beforeEach, describe, expect, it, vi } from 'vitest'
import { Brocoding } from './brocoding'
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
        brocodingAPIKey: 'sk-test-key',
        brocodingAPIModel: 'gpt-4o-mini',
        ...overrides,
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
    } as any)
}

describe('Brocoding', () => {
    beforeEach(() => {
        vi.clearAllMocks()
    })

    it('resolves endpoint, key and model', async () => {
        mockSettings()
        const engine = new Brocoding()
        expect(await engine.getAPIURL()).toBe('https://brocod.ing')
        expect(await engine.getAPIKey()).toBe('sk-test-key')
        expect(await engine.getAPIModel()).toBe('gpt-4o-mini')
        expect(await engine.getAPIURLPath()).toBe('/v1/chat/completions')
    })

    it('lists models from /v1/models with the bearer key', async () => {
        mockSettings()
        const fetcher = vi.fn().mockResolvedValue({
            status: 200,
            json: async () => ({
                data: [{ id: 'gpt-4o-mini' }, { id: 'claude-sonnet-4-5' }],
            }),
        })
        mockedGetUniversalFetch.mockReturnValue(fetcher)

        const engine = new Brocoding()
        const models = await engine.listModels(undefined)

        expect(fetcher).toHaveBeenCalledWith(
            'https://brocod.ing/v1/models',
            expect.objectContaining({
                method: 'GET',
                headers: expect.objectContaining({ Authorization: 'Bearer sk-test-key' }),
            })
        )
        expect(models).toEqual([
            { id: 'gpt-4o-mini', name: 'gpt-4o-mini' },
            { id: 'claude-sonnet-4-5', name: 'claude-sonnet-4-5' },
        ])
    })

    it('returns an empty list when no key is configured', async () => {
        mockSettings({ brocodingAPIKey: '' })
        const engine = new Brocoding()
        expect(await engine.listModels(undefined)).toEqual([])
    })

    it('throws a clear error on an invalid key', async () => {
        mockSettings()
        const fetcher = vi.fn().mockResolvedValue({ status: 401, statusText: 'Unauthorized' })
        mockedGetUniversalFetch.mockReturnValue(fetcher)

        const engine = new Brocoding()
        await expect(engine.listModels(undefined)).rejects.toThrow('Invalid API key')
    })
})
