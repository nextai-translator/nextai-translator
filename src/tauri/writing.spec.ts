import { beforeEach, describe, expect, it, vi } from 'vitest'
import { getEngine } from '../common/engines'
import type { IMessageRequest } from '../common/engines/interfaces'
import { getLangName } from '../common/lang'
import { invalidateTauriSettingsCache } from '../common/polyfills/tauri'
import { actionService } from '../common/services/action'
import * as translation from '../common/translate'
import { withWebDAVLock } from '../common/webdav-schedule'
import { commands } from './bindings'
import { writeText } from './writing'

const settings = {
    writingAction: 'translate',
    writingTargetLanguage: 'fr',
    languageDetectionEngine: 'local',
    provider: 'OpenAI',
}
const sendMessage = vi.fn<[IMessageRequest], Promise<void>>()

vi.mock('../common/utils', () => ({ getSettings: () => settings, defaulti18n: 'en' }))
vi.mock('../common/polyfills/tauri', () => ({ invalidateTauriSettingsCache: vi.fn() }))
vi.mock('../common/webdav-schedule', () => ({ withWebDAVLock: vi.fn((run: () => Promise<unknown>) => run()) }))
vi.mock('../common/universal-fetch', () => ({ getUniversalFetch: vi.fn() }))
vi.mock('../common/engines', () => ({ getEngine: vi.fn(() => ({ sendMessage })) }))
vi.mock('../common/services/action', () => ({ actionService: { getByMode: vi.fn() } }))
vi.mock('./bindings', () => ({
    commands: {
        showWritingIndicator: vi.fn().mockResolvedValue(undefined),
        writeToInput: vi.fn().mockResolvedValue(undefined),
        finishWriting: vi.fn().mockResolvedValue(undefined),
    },
}))

const translate = vi.spyOn(translation, 'translate')
const run = (text: string) => writeText(text, new AbortController())

describe('desktop writing', () => {
    beforeEach(() => {
        vi.clearAllMocks()
        vi.mocked(commands.writeToInput).mockResolvedValue(undefined)
        vi.mocked(commands.finishWriting).mockResolvedValue(undefined)
        settings.writingAction = 'translate'
        settings.writingTargetLanguage = 'fr'
        sendMessage.mockResolvedValue(undefined)
    })

    it('reads the current action for each shortcut and retains the translation target', async () => {
        for (const action of ['translate', 'polishing', 'translate']) {
            settings.writingAction = action
            await run('a test sentence')
            expect(translate).toHaveBeenLastCalledWith(
                expect.objectContaining({
                    action: expect.objectContaining({ mode: action }),
                    writing: true,
                    detectFrom: 'en',
                    detectTo: action === 'translate' ? 'fr' : 'en',
                })
            )
        }
        expect(commands.showWritingIndicator).toHaveBeenLastCalledWith({
            action: 'translate',
            targetLanguage: 'fr',
            language: 'en',
        })
    })

    it('reads the action saved by another window before starting the first shortcut', async () => {
        let saved!: () => void
        const saving = new Promise<void>((resolve) => (saved = resolve))
        vi.mocked(withWebDAVLock).mockImplementationOnce(async (read) => {
            await saving
            return read()
        })
        const writing = run('an unfinished sentence')
        expect(invalidateTauriSettingsCache).not.toHaveBeenCalled()
        expect(commands.showWritingIndicator).not.toHaveBeenCalled()
        settings.writingAction = 'polishing'
        saved()
        await writing
        expect(invalidateTauriSettingsCache).toHaveBeenCalledTimes(1)
        expect(translate).toHaveBeenCalledWith(
            expect.objectContaining({ action: expect.objectContaining({ mode: 'polishing' }) })
        )
    })

    it('uses the saved polishing provider, model and thinking settings only for polishing', async () => {
        vi.mocked(actionService.getByMode).mockResolvedValueOnce({
            idx: 1,
            name: 'Polishing',
            mode: 'polishing',
            createdAt: '1',
            updatedAt: '1',
            provider: 'Claude',
            apiModel: 'test-model',
            thinking: true,
            thinkingLevel: 'low',
        })
        await run('translate this')
        expect(actionService.getByMode).not.toHaveBeenCalled()
        expect(getEngine).toHaveBeenLastCalledWith('OpenAI')
        settings.writingAction = 'polishing'
        await run('polish this')
        expect(actionService.getByMode).toHaveBeenCalledWith('polishing')
        expect(getEngine).toHaveBeenLastCalledWith('Claude')
        expect(sendMessage).toHaveBeenLastCalledWith(
            expect.objectContaining({ modelOverride: 'test-model', thinkingBudget: 5000 })
        )
    })

    it.each([
        ['这句话说得有点有点重复。', 'zh-Hans'],
        ['I was, um, saying this twice twice.', 'en'],
    ])('polishes "%s" in the detected language without a translation target', async (text, lang) => {
        settings.writingAction = 'polishing'
        settings.writingTargetLanguage = ''
        await run(text)
        expect(translate).toHaveBeenCalledWith(
            expect.objectContaining({ detectFrom: lang, detectTo: lang, text, writing: true })
        )
        expect(sendMessage.mock.calls[0][0].commandPrompt).toContain(
            'edit the following sentences in ' + getLangName(lang)
        )
        expect(commands.showWritingIndicator).toHaveBeenCalledWith({ action: 'polishing', language: 'en' })
        expect(commands.finishWriting).toHaveBeenCalledTimes(1)
    })

    it('drains streamed text and newlines before finishing once on repeated terminal callbacks', async () => {
        const calls: string[] = []
        vi.mocked(commands.writeToInput).mockImplementation(async (text) => {
            calls.push(text)
        })
        vi.mocked(commands.finishWriting).mockImplementation(async () => {
            calls.push('[finished]')
        })
        sendMessage.mockImplementationOnce(async ({ onMessage, onError, onFinished }) => {
            await onMessage({ content: 'first', role: '' })
            await onMessage({ content: '\nsecond', role: '' })
            onError('connection lost')
            onFinished('stop')
            await onMessage({ content: 'late', role: '' })
        })
        await run('write some text')
        expect(calls.join('')).toBe('first\nsecond[finished]')
    })

    it('finishes an empty input and recovers after a rejected provider request', async () => {
        await run('  ')
        expect(commands.showWritingIndicator).not.toHaveBeenCalled()
        expect(translate).not.toHaveBeenCalled()
        const error = new Error('provider unavailable')
        const log = vi.spyOn(console, 'error').mockImplementation(() => undefined)
        try {
            sendMessage.mockRejectedValueOnce(error)
            await run('one')
            expect(log).toHaveBeenCalledWith(error)
        } finally {
            log.mockRestore()
        }
        await run('two')
        expect(sendMessage).toHaveBeenCalledTimes(2)
        expect(commands.finishWriting).toHaveBeenCalledTimes(3)
    })

    it('aborts the stream and finishes when the native write rejects', async () => {
        const error = new Error('native write failed')
        const log = vi.spyOn(console, 'error').mockImplementation(() => undefined)
        const controller = new AbortController()
        vi.mocked(commands.writeToInput).mockRejectedValueOnce(error)
        sendMessage.mockImplementationOnce(async ({ onMessage }) => {
            await onMessage({ content: 'result', role: '' })
        })
        try {
            await writeText('input', controller)
            expect(controller.signal.aborted).toBe(true)
            expect(log).toHaveBeenCalledWith(error)
            expect(commands.finishWriting).toHaveBeenCalledTimes(1)
        } finally {
            log.mockRestore()
        }
    })

    it('discards queued and late chunks on cancellation and releases the lock after the active write', async () => {
        const controller = new AbortController()
        let writing!: () => void
        let release!: () => void
        const started = new Promise<void>((resolve) => (writing = resolve))
        vi.mocked(commands.writeToInput).mockImplementationOnce(
            () =>
                new Promise<void>((resolve) => {
                    release = resolve
                    writing()
                })
        )
        sendMessage.mockImplementationOnce(async ({ onMessage }) => {
            await onMessage({ content: 'first', role: '' })
            await started
            await onMessage({ content: 'queued', role: '' })
            controller.abort()
            await onMessage({ content: 'late', role: '' })
            expect(commands.finishWriting).not.toHaveBeenCalled()
            release()
        })
        await writeText('one', controller)
        expect(commands.writeToInput).toHaveBeenCalledTimes(1)
        expect(commands.writeToInput).toHaveBeenCalledWith('first')
        await run('two')
        expect(commands.finishWriting).toHaveBeenCalledTimes(2)
    })
})
