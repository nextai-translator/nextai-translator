import { beforeEach, describe, expect, it, vi } from 'vitest'
import { translate, TranslateQuery } from './translate'
import { getEngine } from './engines'
import { getSettings } from './utils'
import type { Action } from './internal-services/db'
import type { ISettings } from './types'

vi.mock('./engines', () => ({
    getEngine: vi.fn(),
}))

vi.mock('./utils', () => ({
    getSettings: vi.fn().mockResolvedValue({ provider: 'OpenAI' }),
}))

const sendMessage = vi.fn().mockResolvedValue(undefined)

function createQuery(text: string, action: Partial<Action>, signal = new AbortController().signal): TranslateQuery {
    return {
        text,
        detectFrom: 'en',
        detectTo: 'fr',
        action: { idx: 0, name: 'custom', ...action } as Action,
        onMessage: vi.fn(),
        onError: vi.fn(),
        onFinish: vi.fn(),
        signal,
    }
}

describe('translate custom action prompts', () => {
    beforeEach(() => {
        sendMessage.mockClear()
        vi.mocked(getEngine).mockReturnValue({ sendMessage } as unknown as ReturnType<typeof getEngine>)
    })

    it('inserts the text into ${text} as is, even with $ replacement patterns', async () => {
        const text = "price $$5 and $& and $` and $' and $1"
        await translate(createQuery(text, { rolePrompt: 'Role: ${text}', commandPrompt: 'Command: ${text}' }))
        const req = sendMessage.mock.calls[0][0]
        expect(req.rolePrompt).toBe(`Role: ${text}`)
        expect(req.commandPrompt).toBe(`Command: ${text}`)
    })
})

describe('translate word mode', () => {
    beforeEach(() => {
        sendMessage.mockClear()
        vi.mocked(getEngine).mockReturnValue({ sendMessage } as unknown as ReturnType<typeof getEngine>)
    })

    it.each([
        ['zh-Hans', '简体中文'],
        ['zh-Hant', '繁體中文'],
        ['yue', '粤语'],
    ] as const)('asks for the target language when translating a word to %s', async (detectTo, name) => {
        await translate({ ...createQuery('hello', { mode: 'translate' }), detectTo } as TranslateQuery)
        const { rolePrompt } = sendMessage.mock.calls[0][0]
        expect(rolePrompt).toContain(`请将给出的文本翻译成${name}`)
        expect(rolePrompt).toContain(`<${name}含义>`)
    })
})

describe('translate abort', () => {
    beforeEach(() => {
        vi.clearAllMocks()
        vi.mocked(getEngine).mockReturnValue({ sendMessage } as unknown as ReturnType<typeof getEngine>)
    })

    it('rejects with an AbortError before doing anything when the signal is already aborted', async () => {
        const controller = new AbortController()
        controller.abort()

        await expect(translate(createQuery('hello', {}, controller.signal))).rejects.toMatchObject({
            name: 'AbortError',
        })
        expect(getSettings).not.toHaveBeenCalled()
        expect(sendMessage).not.toHaveBeenCalled()
    })

    it('does not reach the engine when aborted while the settings load', async () => {
        const controller = new AbortController()
        vi.mocked(getSettings).mockImplementationOnce(async () => {
            controller.abort('stop')
            return { provider: 'OpenAI' } as ISettings
        })

        await expect(translate(createQuery('hello', {}, controller.signal))).rejects.toMatchObject({
            name: 'AbortError',
        })
        expect(getEngine).not.toHaveBeenCalled()
        expect(sendMessage).not.toHaveBeenCalled()
    })
})
