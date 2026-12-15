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

function createQuery(
    text: string,
    action: Partial<Action>,
    signal = new AbortController().signal
): Exclude<TranslateQuery, { mode: 'big-bang' }> {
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

describe('translate prompts', () => {
    beforeEach(() => {
        sendMessage.mockClear()
        vi.mocked(getEngine).mockReturnValue({ sendMessage } as unknown as ReturnType<typeof getEngine>)
    })

    it.each([
        ['zh-Hans', ' Apple ', '单词原始形态'],
        ['zh-Hans', 'Cat', '单词原始形态'],
        ['fr', 'Apple', 'English-French dictionary'],
    ] as const)('sends only the word for %s lookup of %s', async (target, text, instruction) => {
        const query = createQuery(text, { mode: 'translate' })
        await translate({ ...query, detectTo: target })
        const req = sendMessage.mock.calls[0][0]
        expect(req.commandPrompt).toBe(text.trim())
        expect(req.rolePrompt).toContain(instruction)
    })

    it('keeps the ordinary translation prompt for sentences', async () => {
        await translate(createQuery('Apple is Apple', { mode: 'translate' }))
        expect(sendMessage.mock.calls[0][0].commandPrompt).toBe(
            'Only reply the result and nothing else. Please translate to fr:\n\nApple is Apple'
        )
    })

    it('inserts the text into ${text} as is, even with $ replacement patterns', async () => {
        const text = "price $$5 and $& and $` and $' and $1"
        await translate(createQuery(text, { rolePrompt: 'Role: ${text}', commandPrompt: 'Command: ${text}' }))
        const req = sendMessage.mock.calls[0][0]
        expect(req.rolePrompt).toBe(`Role: ${text}`)
        expect(req.commandPrompt).toBe(`Command: ${text}`)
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
