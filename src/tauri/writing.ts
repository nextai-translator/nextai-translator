import { detectLang, intoLangCode } from '../common/lang'
import { invalidateTauriSettingsCache } from '../common/polyfills/tauri'
import { actionService } from '../common/services/action'
import { translate } from '../common/translate'
import { defaulti18n, getSettings } from '../common/utils'
import { withWebDAVLock } from '../common/webdav-schedule'
import { commands } from './bindings'

export async function writeText(text: string, controller: AbortController) {
    const { signal } = controller
    const chunks: string[] = []
    let pending = Promise.resolve()
    let finished = false

    // The native writing lock must remain held until the last queued write completes.
    const finish = () => {
        if (finished) return
        finished = true
        pending = pending.then(() => commands.finishWriting()).catch(console.error)
    }
    const cancel = () => {
        chunks.length = 0
        finish()
    }
    signal.addEventListener('abort', cancel, { once: true })
    try {
        if (signal.aborted || !text.trim()) return
        // Read after any pending settings-window save, even if its broadcast has not arrived.
        const {
            writingAction,
            writingTargetLanguage,
            i18n = defaulti18n,
        } = await withWebDAVLock(() => {
            invalidateTauriSettingsCache()
            return getSettings()
        })
        if (signal.aborted || (writingAction === 'translate' && !writingTargetLanguage)) return

        pending = commands
            .showWritingIndicator(
                writingAction === 'polishing'
                    ? { action: writingAction, language: i18n }
                    : { action: writingAction, targetLanguage: writingTargetLanguage, language: i18n }
            )
            .catch(console.error)

        const [sourceLang, polishingAction] = await Promise.all([
            detectLang(text),
            writingAction === 'polishing' ? actionService.getByMode('polishing') : undefined,
        ])
        if (signal.aborted) return
        const timestamp = String(Date.now())
        await translate({
            writing: true,
            action: polishingAction ?? {
                idx: 0,
                name: 'writing',
                mode: writingAction,
                createdAt: timestamp,
                updatedAt: timestamp,
            },
            signal,
            text,
            detectFrom: sourceLang,
            detectTo: writingAction === 'polishing' ? sourceLang : intoLangCode(writingTargetLanguage),
            onMessage: async ({ content }) => {
                if (finished || !content) return
                chunks.push(content)
                // Combine deltas received while the previous native write was in flight.
                if (chunks.length === 1) {
                    pending = pending
                        .then(async () => {
                            if (chunks.length) await commands.writeToInput(chunks.splice(0).join(''))
                        })
                        .catch((error) => {
                            console.error(error)
                            controller.abort()
                        })
                }
            },
            onError: finish,
            onFinish: finish,
        })
    } catch (error) {
        if (!signal.aborted) console.error(error)
    } finally {
        finish()
        await pending
        signal.removeEventListener('abort', cancel)
    }
}
