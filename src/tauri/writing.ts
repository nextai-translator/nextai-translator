import { detectLang, intoLangCode } from '../common/lang'
import { translate } from '../common/translate'
import { defaulti18n, getSettings } from '../common/utils'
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
        const { writingAction, writingTargetLanguage, i18n = defaulti18n } = await getSettings()
        if (signal.aborted || (writingAction === 'translate' && !writingTargetLanguage)) return

        pending = commands
            .showWritingIndicator(
                writingAction === 'polishing'
                    ? { action: writingAction, language: i18n }
                    : { action: writingAction, targetLanguage: writingTargetLanguage, language: i18n }
            )
            .catch(console.error)

        const sourceLang = await detectLang(text)
        if (signal.aborted) return
        const timestamp = String(Date.now())
        await translate({
            writing: true,
            action: { idx: 0, name: 'writing', mode: writingAction, createdAt: timestamp, updatedAt: timestamp },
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
