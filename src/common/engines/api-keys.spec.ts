import { afterEach, describe, expect, it, vi } from 'vitest'
import { getSettings } from '../utils'
import { Azure } from './azure'
import { OpenAI } from './openai'

vi.mock('../utils', () => ({
    defaultAPIURL: 'https://api.openai.com',
    defaultAPIURLPath: '/v1/chat/completions',
    fetchSSE: vi.fn(),
    getSettings: vi.fn(),
}))

describe('multiple API keys', () => {
    afterEach(() => {
        vi.restoreAllMocks()
    })

    // Math.random() values that would land on every slot of a three-slot split.
    const randoms = [0, 0.4, 0.7, 0.99]

    async function pickAll(read: () => Promise<string>) {
        const picked: string[] = []
        for (const value of randoms) {
            vi.spyOn(Math, 'random').mockReturnValue(value)
            picked.push(await read())
        }
        return picked
    }

    it.each(['sk-a,sk-b,', 'sk-a,,sk-b', 'sk-a, sk-b, '])('OpenAI never picks an empty key from %j', async (keys) => {
        vi.mocked(getSettings).mockResolvedValue({ apiKeys: keys } as never)
        const picked = await pickAll(() => new OpenAI().getAPIKey())
        expect(picked.every((key) => key === 'sk-a' || key === 'sk-b')).toBe(true)
    })

    it('Azure never picks an empty key from a list with a trailing comma', async () => {
        vi.mocked(getSettings).mockResolvedValue({ azureAPIKeys: 'az-a,az-b,' } as never)
        const picked = await pickAll(() => new Azure().getAPIKey())
        expect(picked.every((key) => key === 'az-a' || key === 'az-b')).toBe(true)
    })

    it('keeps a single key and returns an empty string when none is set', async () => {
        vi.mocked(getSettings).mockResolvedValue({ apiKeys: ' sk-a ' } as never)
        expect(await new OpenAI().getAPIKey()).toBe('sk-a')
        vi.mocked(getSettings).mockResolvedValue({ apiKeys: '' } as never)
        expect(await new OpenAI().getAPIKey()).toBe('')
    })
})
