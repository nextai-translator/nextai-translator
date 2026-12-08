/* eslint-disable camelcase */
import { urlJoin } from 'url-join-ts'
import qs from 'qs'
import { markPerf, setPerfMeta } from '../perf'
import { getUniversalFetch } from '../universal-fetch'
import { fetchSSE, getSettings } from '../utils'
import { AbstractEngine } from './abstract-engine'
import { IMessageRequest, IModel, IModelThinkingSpec, ThinkingLevel } from './interfaces'
import {
    buildModelCacheKey,
    dedupeInFlightModels,
    getCachedModelCapabilities,
    saveModelCapabilities,
} from './model-cache'
import {
    clampThinkingLevel,
    extractGeminiCachedFacts,
    GEMINI_FALLBACK_MODELS,
    IRawCachedGeminiCapabilities,
    IRawGeminiModel,
    isGeminiChatModel,
    isGeminiDeprecatedModel,
    normalizeModelId,
    parseGeminiModelCapabilities,
    resolveGeminiThinkingSpecFallback,
    resolveModelThinkingSpec,
} from './model-capabilities'

const DEFAULT_GEMINI_API_URL = 'https://generativelanguage.googleapis.com'
const GEMINI_MAX_MODEL_PAGES = 10

const SAFETY_SETTINGS = [
    {
        category: 'HARM_CATEGORY_HARASSMENT',
        threshold: 'OFF',
    },
    {
        category: 'HARM_CATEGORY_HATE_SPEECH',
        threshold: 'OFF',
    },
    {
        category: 'HARM_CATEGORY_SEXUALLY_EXPLICIT',
        threshold: 'OFF',
    },
    {
        category: 'HARM_CATEGORY_DANGEROUS_CONTENT',
        threshold: 'OFF',
    },
]

function normalizeGeminiApiUrl(apiUrl: string | undefined): string {
    return apiUrl?.trim() || DEFAULT_GEMINI_API_URL
}

function buildGeminiApiBaseUrl(apiUrl: string): string {
    const base = apiUrl.trim().replace(/\/+$/, '')
    return /\/v1beta$/i.test(base) ? base : urlJoin(base, '/v1beta')
}

// userscriptFetch implements resp.json() synchronously (returning parsed JSON rather than a Promise),
// so calling resp.json().catch(...) throws a TypeError in userscripts.
async function safeReadJson(resp: { json: () => unknown }): Promise<unknown> {
    try {
        return await resp.json()
    } catch {
        return undefined
    }
}

function extractGeminiError(status: number, statusText: string, body: unknown): string {
    const record = body && typeof body === 'object' ? (body as Record<string, unknown>) : undefined
    const error = record?.error
    const message =
        error && typeof error === 'object' && typeof (error as Record<string, unknown>).message === 'string'
            ? ((error as Record<string, unknown>).message as string)
            : undefined
    return message || `Failed to fetch Gemini models: ${status} ${statusText}`
}

function buildGeminiThinkingConfig(
    spec: IModelThinkingSpec,
    thinkingEnabled: boolean,
    thinkingLevel?: ThinkingLevel
): { config?: Record<string, unknown>; perfThinking: string } {
    if (!spec.supported) {
        return { config: undefined, perfThinking: 'unsupported' }
    }
    if (!thinkingEnabled) {
        if (spec.mode === 'level') {
            return {
                config: { thinkingLevel: spec.offLevel },
                perfThinking: `off:${spec.offLevel}`,
            }
        }
        if (spec.mode === 'budget') {
            return {
                config: { thinkingBudget: spec.offBudget ?? 0 },
                perfThinking: spec.canDisable ? 'off' : `off:${spec.offLevel}`,
            }
        }
        return { config: undefined, perfThinking: 'unsupported' }
    }
    const clamped = clampThinkingLevel(thinkingLevel, spec)
    if (spec.mode === 'level') {
        return {
            config: { thinkingLevel: clamped },
            perfThinking: `level:${clamped}`,
        }
    }
    if (spec.mode === 'budget') {
        return {
            config: { thinkingBudget: spec.budgetMap?.[clamped] ?? 8192 },
            perfThinking: `budget:${clamped}`,
        }
    }
    return { config: undefined, perfThinking: 'unsupported' }
}

// Resolves the thinkingConfig generation field for a model, per
// https://ai.google.dev/gemini-api/docs/generate-content/thinking and
// https://ai.google.dev/gemma/docs/core/gemma_on_gemini_api
// `capabilityThinking` is the `thinking` flag reported by the models API:
// false means the model rejects thinkingConfig, undefined means unknown.
export function resolveGeminiThinkingConfig(
    model: string,
    thinkingEnabled: boolean,
    capabilityThinking?: boolean,
    thinkingLevel?: ThinkingLevel
): Record<string, unknown> | undefined {
    if (capabilityThinking === false) {
        return undefined
    }
    const spec = resolveGeminiThinkingSpecFallback(model)
    return buildGeminiThinkingConfig(spec, thinkingEnabled, thinkingLevel).config
}

function createAbortError(): Error {
    const err = new Error('The operation was aborted.')
    err.name = 'AbortError'
    return err
}

export class Gemini extends AbstractEngine {
    async listModels(apiKey: string | undefined): Promise<IModel[]> {
        const trimmedKey = apiKey?.trim()
        if (!trimmedKey) {
            return GEMINI_FALLBACK_MODELS
        }
        const settings = await getSettings()
        const geminiAPIURL = normalizeGeminiApiUrl(settings.geminiAPIURL)
        const cacheKey = buildModelCacheKey('Gemini', geminiAPIURL, trimmedKey)
        return dedupeInFlightModels(cacheKey, async () => {
            const baseModelsUrl = `${buildGeminiApiBaseUrl(geminiAPIURL)}/models`
            const fetcher = getUniversalFetch()
            const rawModels: IRawGeminiModel[] = []
            const seenPageTokens = new Set<string>()
            let pageToken: string | undefined

            for (let page = 0; page < GEMINI_MAX_MODEL_PAGES; page += 1) {
                const query = qs.stringify(
                    {
                        key: trimmedKey,
                        pageSize: 1000,
                        ...(pageToken ? { pageToken } : {}),
                    },
                    { addQueryPrefix: true }
                )
                const resp = await fetcher(`${baseModelsUrl}${query}`, {
                    method: 'GET',
                    headers: {
                        'Content-Type': 'application/json',
                    },
                })
                const isOk = typeof resp.ok === 'boolean' ? resp.ok : resp.status >= 200 && resp.status < 300
                const jsn = (await safeReadJson(resp)) as
                    | { models?: unknown; nextPageToken?: unknown; error?: unknown }
                    | undefined
                if (!isOk) {
                    // Surface the API's own reason (bad key, region, quota...) instead of
                    // an empty list, which leaves the model dropdown silently unopenable.
                    throw new Error(extractGeminiError(resp.status, resp.statusText ?? '', jsn))
                }
                if (!jsn || typeof jsn !== 'object') {
                    throw new Error(extractGeminiError(resp.status, resp.statusText ?? '', jsn))
                }
                if (!Array.isArray(jsn.models)) {
                    break
                }
                rawModels.push(...(jsn.models as IRawGeminiModel[]))

                const nextPageToken =
                    typeof jsn.nextPageToken === 'string' && jsn.nextPageToken.trim()
                        ? jsn.nextPageToken.trim()
                        : undefined
                if (!nextPageToken || seenPageTokens.has(nextPageToken)) {
                    break
                }
                seenPageTokens.add(nextPageToken)
                pageToken = nextPageToken
            }

            const apiReportsThinking = rawModels.some((model) => typeof model?.thinking === 'boolean')
            const rawFacts: Record<string, IRawCachedGeminiCapabilities> = {}
            const seenFactIds = new Set<string>()
            for (const raw of rawModels) {
                if (!raw || typeof raw.name !== 'string' || !raw.name.trim()) {
                    continue
                }
                const id = normalizeModelId(raw.name)
                if (!id || seenFactIds.has(id)) {
                    continue
                }
                seenFactIds.add(id)
                const facts = extractGeminiCachedFacts(raw, { apiReportsThinking })
                if (facts && id !== '__proto__') {
                    rawFacts[id] = facts
                }
            }
            await saveModelCapabilities('Gemini', geminiAPIURL, trimmedKey, rawFacts)

            const models: IModel[] = []
            const seenIds = new Set<string>()
            for (const raw of rawModels) {
                if (!raw || typeof raw.name !== 'string' || !raw.name.trim()) {
                    continue
                }
                const id = normalizeModelId(raw.name)
                if (!id || seenIds.has(id)) {
                    continue
                }
                if (!isGeminiChatModel(raw) || isGeminiDeprecatedModel(raw)) {
                    continue
                }
                seenIds.add(id)
                const displayName = typeof raw.displayName === 'string' ? raw.displayName.trim() : ''
                const description = typeof raw.description === 'string' ? raw.description.trim() : ''
                models.push({
                    id,
                    name: displayName || id,
                    ...(description ? { description } : {}),
                    capabilities: parseGeminiModelCapabilities(raw, { apiReportsThinking }),
                })
            }
            return models
        })
    }

    async getModel() {
        const settings = await getSettings()
        return settings.geminiAPIModel ?? ''
    }

    async sendMessage(req: IMessageRequest): Promise<void> {
        if (req.signal.aborted) {
            throw createAbortError()
        }
        const settings = await getSettings()
        const apiKey = settings.geminiAPIKey
        const geminiAPIURL = normalizeGeminiApiUrl(settings.geminiAPIURL)
        const rawModel = req.modelOverride || (await this.getModel()) || ''
        const model = normalizeModelId(rawModel)
        const url =
            `${buildGeminiApiBaseUrl(geminiAPIURL)}/models/${model}:streamGenerateContent` +
            qs.stringify({ key: apiKey, alt: 'sse' }, { addQueryPrefix: true })
        const headers = {
            'Content-Type': 'application/json',
            'User-Agent':
                'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.77 Safari/537.36 Edg/91.0.864.41',
        }

        // Configure thinking based on user preference and cached/inferred model capabilities.
        // Never calls /v1beta/models on the hot path; falls back to name heuristics on cache miss.
        // See: https://ai.google.dev/gemini-api/docs/thinking
        const cachedCapabilities = model
            ? await getCachedModelCapabilities('Gemini', geminiAPIURL, apiKey, model)
            : undefined
        const spec = resolveModelThinkingSpec('Gemini', model, cachedCapabilities)
        const thinkingEnabled = req.thinkingEnabled ?? Boolean(settings.thinkingEnabled)
        const requestedLevel = req.thinkingLevel ?? settings.geminiThinkingLevel
        const { config: thinkingConfig, perfThinking } = buildGeminiThinkingConfig(
            spec,
            thinkingEnabled,
            requestedLevel
        )

        const body = {
            contents: [
                {
                    role: 'user',
                    parts: [
                        {
                            text: req.rolePrompt ? req.rolePrompt + '\n\n' + req.commandPrompt : req.commandPrompt,
                        },
                    ],
                },
            ],
            safetySettings: SAFETY_SETTINGS,
            generationConfig: thinkingConfig ? { thinkingConfig } : {},
        }

        let hasError = false
        let finished = false
        if (req.signal.aborted) {
            throw createAbortError()
        }
        setPerfMeta('model', model)
        setPerfMeta('thinking', perfThinking)
        markPerf('request')
        let hasFirstToken = false
        await fetchSSE(url, {
            method: 'POST',
            headers,
            body: JSON.stringify(body),
            signal: req.signal,
            usePartialArrayJSONParser: false,
            onMessage: async (msg) => {
                if (finished) return
                let resp
                try {
                    resp = JSON.parse(msg)
                } catch (e) {
                    hasError = true
                    finished = true
                    req.onError(JSON.stringify(e))
                    return
                }
                if (!resp.candidates || resp.candidates.length === 0) {
                    hasError = true
                    finished = true
                    req.onError('no candidates')
                    return
                }
                const candidate = resp.candidates[0]
                // The last candidate often carries both the final text and
                // finishReason. Skip thought parts and join all visible text parts.
                const parts = Array.isArray(candidate.content?.parts) ? candidate.content.parts : []
                const targetTxt = parts
                    .filter(
                        (part: unknown): part is { text: string; thought?: boolean } =>
                            Boolean(part) &&
                            typeof part === 'object' &&
                            (part as { thought?: unknown }).thought !== true &&
                            typeof (part as { text?: unknown }).text === 'string' &&
                            (part as { text: string }).text.length > 0
                    )
                    .map((part: { text: string }) => part.text)
                    .join('')
                if (targetTxt) {
                    if (!hasFirstToken) {
                        hasFirstToken = true
                        markPerf('first-token')
                    }
                    await req.onMessage({ content: targetTxt, role: '' })
                }
                if (candidate.finishReason && candidate.finishReason !== 'STOP') {
                    finished = true
                    // The UI treats max_tokens as a length limit, not a failure.
                    // Gemini spells the same reason MAX_TOKENS.
                    req.onFinished(candidate.finishReason === 'MAX_TOKENS' ? 'max_tokens' : candidate.finishReason)
                }
            },
            onError: (err) => {
                hasError = true
                if (err instanceof Error) {
                    req.onError(err.message)
                    return
                }
                if (typeof err === 'string') {
                    req.onError(err)
                    return
                }
                if (typeof err === 'object') {
                    const item = err[0]
                    if (item && item.error && item.error.message) {
                        req.onError(item.error.message)
                        return
                    }
                }
                const { error } = err
                if (error instanceof Error) {
                    req.onError(error.message)
                    return
                }
                if (typeof error === 'object') {
                    const { message } = error
                    if (message) {
                        if (typeof message === 'string') {
                            req.onError(message)
                        } else {
                            req.onError(JSON.stringify(message))
                        }
                        return
                    }
                }
                req.onError('Unknown error')
            },
        })

        if (!finished && !hasError) {
            req.onFinished('stop')
        }
    }
}
