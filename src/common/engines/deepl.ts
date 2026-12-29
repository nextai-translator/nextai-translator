/* eslint-disable camelcase */
import { urlJoin } from 'url-join-ts'
import type { LangCode } from '../lang'
import { getUniversalFetch } from '../universal-fetch'
import { defaultDeepLAPIURL, getSettings } from '../utils'
import { AbstractEngine } from './abstract-engine'
import { IMessageRequest, IModel } from './interfaces'

const targetLanguages: Partial<Record<LangCode, string>> = {
    'ar': 'AR',
    'bg': 'BG',
    'cs': 'CS',
    'da': 'DA',
    'de': 'DE',
    'el': 'EL',
    'en': 'EN-US',
    'en-US': 'EN-US',
    'en-GB': 'EN-GB',
    'en-CA': 'EN-US',
    'en-AU': 'EN-US',
    'es': 'ES',
    'et': 'ET',
    'fi': 'FI',
    'fr': 'FR',
    'he': 'HE',
    'hu': 'HU',
    'id': 'ID',
    'it': 'IT',
    'ja': 'JA',
    'ko': 'KO',
    'ko-banmal': 'KO',
    'nl': 'NL',
    'pl': 'PL',
    'pt': 'PT-BR',
    'ru': 'RU',
    'sv': 'SV',
    'th': 'TH',
    'tr': 'TR',
    'uk': 'UK',
    'vi': 'VI',
    'zh-Hans': 'ZH-HANS',
    'zh-Hant': 'ZH-HANT',
}

interface DeepLResponse {
    translations?: { text?: string }[]
    message?: string
}

export function deepLTargetLanguage(lang: LangCode | undefined): string | undefined {
    return lang ? targetLanguages[lang] : undefined
}

export class DeepL extends AbstractEngine {
    async listModels(apiKey: string | undefined): Promise<IModel[]> {
        return apiKey ? [{ id: 'Translator', name: 'Translator' }] : []
    }

    async getModel() {
        return 'Translator'
    }

    async sendMessage(req: IMessageRequest): Promise<void> {
        if (!req.isTranslation) {
            throw new Error('DeepL only supports the Translate action.')
        }
        const targetLang = deepLTargetLanguage(req.targetLang)
        if (!targetLang) {
            throw new Error(`DeepL does not support the target language "${req.targetLang ?? 'unknown'}".`)
        }
        if (req.text === undefined) {
            throw new Error('DeepL requires the source text.')
        }

        const settings = await getSettings()
        if (!settings.deeplAPIKey) {
            throw new Error('DeepL API key is required.')
        }
        const apiURL = settings.deeplAPIURL?.trim() || defaultDeepLAPIURL
        const fetcher = getUniversalFetch()
        const resp = await fetcher(urlJoin(apiURL, '/v2/translate'), {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
                'Authorization': `DeepL-Auth-Key ${settings.deeplAPIKey}`,
            },
            body: JSON.stringify({
                text: [req.text],
                target_lang: targetLang,
            }),
            signal: req.signal,
        })
        req.onStatusCode?.(resp.status)
        const data = (await resp.json().catch(() => undefined)) as DeepLResponse | undefined
        if (!resp.ok) {
            throw new Error(data?.message ?? `DeepL API request failed: ${resp.status} ${resp.statusText}`)
        }
        const translatedText = data?.translations?.[0]?.text
        if (typeof translatedText !== 'string') {
            throw new Error('DeepL API returned no translation.')
        }
        await req.onMessage({ content: translatedText, role: 'assistant', isFullText: true })
        req.onFinished('stop')
    }
}
