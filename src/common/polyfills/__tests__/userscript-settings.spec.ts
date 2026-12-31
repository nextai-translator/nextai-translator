import { beforeEach, describe, expect, it, vi } from 'vitest'
import { userscriptBrowser } from '../userscript'

describe('userscript settings storage', () => {
    let stored: Record<string, unknown>

    beforeEach(() => {
        stored = {}
        vi.stubGlobal('GM', {
            getValue: async (key: string, defaultValue: unknown) => (key in stored ? stored[key] : defaultValue),
            setValue: async (key: string, value: unknown) => {
                await Promise.resolve()
                stored[key] = value
            },
        })
    })

    it('saves a setting that is turned off or cleared', async () => {
        const { sync } = userscriptBrowser.storage
        await sync.set({ autoTranslate: true, apiKeys: 'key' })
        await sync.set({ autoTranslate: false, apiKeys: '' })

        expect(await sync.get(['autoTranslate', 'apiKeys'])).toEqual({ autoTranslate: false, apiKeys: '' })
    })

    it('keeps the stored value of a setting that is undefined', async () => {
        const { sync } = userscriptBrowser.storage
        await sync.set({ provider: 'OpenAI' })
        await sync.set({ provider: undefined })

        expect(await sync.get(['provider'])).toEqual({ provider: 'OpenAI' })
    })
})
