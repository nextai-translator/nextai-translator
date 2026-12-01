import { beforeEach, describe, expect, it, vi } from 'vitest'

const stored: Record<string, unknown> = {}

vi.mock('webextension-polyfill', () => ({
    default: {
        storage: {
            sync: {
                get: async (keys: string[]) => Object.fromEntries(keys.map((key) => [key, stored[key]])),
                set: async () => undefined,
            },
        },
    },
}))

vi.mock('@/tauri/bindings', () => ({ commands: {}, events: {} }))

const { getSettings } = await import('./utils')

describe('default OpenAI model (#1963)', () => {
    beforeEach(() => {
        for (const key of Object.keys(stored)) {
            delete stored[key]
        }
    })

    it('defaults to gpt-6-luna when no model is saved', async () => {
        expect((await getSettings()).apiModel).toBe('gpt-6-luna')
    })

    it('moves a saved gpt-5-nano on the OpenAI API to gpt-6-luna', async () => {
        Object.assign(stored, { provider: 'OpenAI', apiURL: 'https://api.openai.com/', apiModel: 'gpt-5-nano' })
        expect((await getSettings()).apiModel).toBe('gpt-6-luna')
    })

    it('moves gpt-5-nano when no provider or URL was ever saved', async () => {
        Object.assign(stored, { apiModel: 'gpt-5-nano' })
        expect((await getSettings()).apiModel).toBe('gpt-6-luna')
    })

    it('keeps gpt-5-nano behind another API URL', async () => {
        Object.assign(stored, { provider: 'OpenAI', apiURL: 'https://proxy.example.com', apiModel: 'gpt-5-nano' })
        expect((await getSettings()).apiModel).toBe('gpt-5-nano')
    })

    it('keeps other models people picked', async () => {
        Object.assign(stored, { provider: 'OpenAI', apiModel: 'gpt-5-mini' })
        expect((await getSettings()).apiModel).toBe('gpt-5-mini')
    })
})
