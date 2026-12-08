import { beforeEach, describe, expect, it, vi } from 'vitest'
import { translate, TranslateQuery } from './translate'
import { getEngine } from './engines'
import { getSettings } from './utils'
import type { Action } from './internal-services/db'

vi.mock('./engines', () => ({
    getEngine: vi.fn(),
}))

vi.mock('./utils', () => ({
    getSettings: vi.fn().mockResolvedValue({ provider: 'OpenAI' }),
}))

const sendMessage = vi.fn().mockResolvedValue(undefined)

function createQuery(text: string, action: Partial<Action>): TranslateQuery {
    return {
        text,
        detectFrom: 'en',
        detectTo: 'fr',
        action: { idx: 0, name: 'custom', ...action } as Action,
        onMessage: vi.fn(),
        onError: vi.fn(),
        onFinish: vi.fn(),
        signal: new AbortController().signal,
    }
}

describe('translate custom action prompts', () => {
    beforeEach(() => {
        sendMessage.mockClear()
        vi.mocked(getEngine).mockReturnValue({ sendMessage } as unknown as ReturnType<typeof getEngine>)
    })

    it('inserts the text into ${text} as is, even with $ replacement patterns', async () => {
        vi.mocked(getSettings).mockResolvedValue({ provider: 'OpenAI' } as never)
        const text = "price $$5 and $& and $` and $' and $1"
        await translate(createQuery(text, { rolePrompt: 'Role: ${text}', commandPrompt: 'Command: ${text}' }))
        const req = sendMessage.mock.calls[0][0]
        expect(req.rolePrompt).toBe(`Role: ${text}`)
        expect(req.commandPrompt).toBe(`Command: ${text}`)
    })

    it('passes resolved Claude thinkingEnabled and thinkingLevel from settings and per-action overrides', async () => {
        vi.mocked(getSettings).mockResolvedValue({
            provider: 'Claude',
            claudeThinking: true,
            claudeThinkingLevel: 'xhigh',
        } as never)

        // Inherit global Claude thinking settings
        await translate(createQuery('hello', {}))
        expect(sendMessage.mock.calls[0][0]).toMatchObject({
            thinkingEnabled: true,
            thinkingLevel: 'xhigh',
        })

        // Explicit per-action OFF override takes precedence over global claudeThinking: true
        await translate(createQuery('hello', { thinking: false }))
        expect(sendMessage.mock.calls[1][0]).toMatchObject({
            thinkingEnabled: false,
            thinkingLevel: 'xhigh',
        })

        // Explicit per-action dynamic tier override
        await translate(createQuery('hello', { thinking: true, thinkingLevel: 'ultra' }))
        expect(sendMessage.mock.calls[2][0]).toMatchObject({
            thinkingEnabled: true,
            thinkingLevel: 'ultra',
        })

        // Leave thinkingLevel undefined when neither action nor settings specifies it so engine uses model defaultLevel
        vi.mocked(getSettings).mockResolvedValue({
            provider: 'Claude',
            claudeThinking: true,
        } as never)
        await translate(createQuery('hello', {}))
        expect(sendMessage.mock.calls[3][0].thinkingEnabled).toBe(true)
        expect(sendMessage.mock.calls[3][0].thinkingLevel).toBeUndefined()
    })

    it('passes resolved Gemini thinkingEnabled and thinkingLevel while isolating legacy action bug signatures', async () => {
        vi.mocked(getSettings).mockResolvedValue({
            provider: 'Gemini',
            thinkingEnabled: true,
            geminiThinkingLevel: 'xhigh',
        } as never)

        // Inherit global Gemini thinking settings
        await translate(createQuery('hello', {}))
        expect(sendMessage.mock.calls[0][0]).toMatchObject({
            thinkingEnabled: true,
            thinkingLevel: 'xhigh',
        })

        // Legacy `{ thinking: false, thinkingLevel: 'medium' }` bug signature is ignored -> inherits global
        await translate(createQuery('hello', { thinking: false, thinkingLevel: 'medium' }))
        expect(sendMessage.mock.calls[1][0]).toMatchObject({
            thinkingEnabled: true,
            thinkingLevel: 'xhigh',
        })

        // Explicit per-action OFF override (without thinkingLevel) overrides global thinkingEnabled: true
        await translate(createQuery('hello', { thinking: false }))
        expect(sendMessage.mock.calls[2][0]).toMatchObject({
            thinkingEnabled: false,
            thinkingLevel: 'xhigh',
        })

        // Per-action Gemini override when global provider is different
        vi.mocked(getSettings).mockResolvedValue({
            provider: 'OpenAI',
            thinkingEnabled: false,
        } as never)
        await translate(createQuery('hello', { provider: 'Gemini', thinking: true, thinkingLevel: 'high' }))
        expect(sendMessage.mock.calls[3][0]).toMatchObject({
            thinkingEnabled: true,
            thinkingLevel: 'high',
        })

        // Leave thinkingLevel undefined when neither action nor settings sets it
        vi.mocked(getSettings).mockResolvedValue({
            provider: 'Gemini',
            thinkingEnabled: true,
        } as never)
        await translate(createQuery('hello', {}))
        expect(sendMessage.mock.calls[4][0].thinkingEnabled).toBe(true)
        expect(sendMessage.mock.calls[4][0].thinkingLevel).toBeUndefined()
    })

    it('aborts with AbortError before calling engine when signal aborts before or during getSettings', async () => {
        const preAborted = new AbortController()
        preAborted.abort()
        await expect(translate({ ...createQuery('hello', {}), signal: preAborted.signal })).rejects.toMatchObject({
            name: 'AbortError',
        })
        expect(sendMessage).not.toHaveBeenCalled()

        const controller = new AbortController()
        vi.mocked(getSettings).mockImplementationOnce(async () => {
            controller.abort()
            return { provider: 'Gemini' } as never
        })
        await expect(translate({ ...createQuery('hello', {}), signal: controller.signal })).rejects.toMatchObject({
            name: 'AbortError',
        })
        expect(sendMessage).not.toHaveBeenCalled()
    })
})
