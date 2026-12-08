/* eslint-disable camelcase */
import { urlJoin } from 'url-join-ts'
import { CUSTOM_MODEL_ID } from '../constants'
import { markPerf, setPerfMeta } from '../perf'
import { getUniversalFetch } from '../universal-fetch'
import { fetchSSE, getSettings } from '../utils'
import { AbstractEngine } from './abstract-engine'
import { effortForThinkingBudget } from './claude-request'
import { IListModelsOptions, IMessageRequest, IModel, ThinkingLevel } from './interfaces'
import { getCachedModelCapabilities, getOrFetchModels } from './model-cache'
import {
    CLAUDE_FALLBACK_MODELS,
    clampThinkingLevel,
    IRawAnthropicModel,
    isClaudeRetiredModel,
    parseAnthropicModelCapabilities,
    resolveModelThinkingSpec,
} from './model-capabilities'

const ANTHROPIC_VERSION = '2023-06-01'
const DEFAULT_CLAUDE_API_URL = 'https://api.anthropic.com'
const CLAUDE_MAX_MODEL_PAGES = 5

function normalizeClaudeApiUrl(apiUrl: string | undefined): string {
    return apiUrl?.trim() || DEFAULT_CLAUDE_API_URL
}

function buildClaudeModelsBaseUrl(apiUrl: string): string {
    const base = apiUrl.trim().replace(/\/+$/, '')
    return /\/v1$/i.test(base) ? `${base}/models` : urlJoin(base, '/v1/models')
}

function extractAnthropicError(status: number, statusText: string, body: unknown): string {
    const record = body && typeof body === 'object' ? (body as Record<string, unknown>) : undefined
    const error = record?.error
    const message =
        typeof error === 'string'
            ? error
            : error && typeof error === 'object' && typeof (error as Record<string, unknown>).message === 'string'
            ? ((error as Record<string, unknown>).message as string)
            : typeof record?.message === 'string'
            ? record.message
            : undefined
    return message || `Could not load the model list (HTTP ${status}${statusText ? ` ${statusText}` : ''})`
}

function capMaxTokens(desired: number, maxOutputTokens?: number): number {
    if (typeof maxOutputTokens === 'number' && maxOutputTokens > 0) {
        return Math.min(desired, maxOutputTokens)
    }
    return desired
}

function isStandardAdaptiveTier(effort: ThinkingLevel): boolean {
    return effort === 'minimal' || effort === 'low' || effort === 'medium' || effort === 'high'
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

function createAbortError(): Error {
    const err = new Error('The operation was aborted.')
    err.name = 'AbortError'
    return err
}

export class Claude extends AbstractEngine {
    supportCustomModel(): boolean {
        return true
    }

    async getModel(): Promise<string> {
        const settings = await getSettings()
        if (settings.claudeAPIModel === CUSTOM_MODEL_ID) {
            return settings.claudeCustomModelName ?? ''
        }
        return settings.claudeAPIModel ?? ''
    }

    async listModels(apiKey: string | undefined, options?: IListModelsOptions): Promise<IModel[]> {
        const trimmedKey = apiKey?.trim()
        if (!trimmedKey) {
            return []
        }
        const settings = await getSettings()
        const apiURL = normalizeClaudeApiUrl(options?.apiURL?.trim() || settings.claudeAPIURL)
        return getOrFetchModels({
            provider: 'Claude',
            apiUrl: apiURL,
            apiKey: trimmedKey,
            forceRefresh: options?.forceRefresh,
            fetcher: async () => {
                const baseModelsUrl = buildClaudeModelsBaseUrl(apiURL)
                const fetcher = getUniversalFetch()
                const headers = {
                    'x-api-key': trimmedKey,
                    'anthropic-version': ANTHROPIC_VERSION,
                    'anthropic-dangerous-direct-browser-access': 'true',
                }
                const models: IModel[] = []
                const seenIds = new Set<string>()
                const seenLastIds = new Set<string>()
                let afterId: string | undefined

                for (let page = 0; page < CLAUDE_MAX_MODEL_PAGES; page += 1) {
                    const query = afterId ? `?limit=1000&after_id=${encodeURIComponent(afterId)}` : '?limit=1000'
                    const resp = await fetcher(`${baseModelsUrl}${query}`, {
                        method: 'GET',
                        headers,
                    })
                    const isOk = typeof resp.ok === 'boolean' ? resp.ok : resp.status >= 200 && resp.status < 300
                    if (!isOk) {
                        if ((resp.status === 404 || resp.status === 405 || resp.status === 501) && page === 0) {
                            return CLAUDE_FALLBACK_MODELS
                        }
                        const errBody = await safeReadJson(resp)
                        throw new Error(extractAnthropicError(resp.status, resp.statusText ?? '', errBody))
                    }
                    const body = (await safeReadJson(resp)) as
                        | { data?: unknown; has_more?: unknown; last_id?: unknown }
                        | undefined
                    if (!body || !Array.isArray(body.data)) {
                        throw new Error(extractAnthropicError(resp.status, resp.statusText ?? '', body))
                    }
                    for (const raw of body.data as IRawAnthropicModel[]) {
                        if (!raw || typeof raw.id !== 'string' || !raw.id.trim() || seenIds.has(raw.id)) {
                            continue
                        }
                        if (isClaudeRetiredModel(raw)) {
                            continue
                        }
                        seenIds.add(raw.id)
                        models.push({
                            id: raw.id,
                            name: raw.display_name || raw.id,
                            capabilities: parseAnthropicModelCapabilities(raw),
                        })
                    }
                    if (
                        !body.has_more ||
                        typeof body.last_id !== 'string' ||
                        !body.last_id ||
                        seenLastIds.has(body.last_id)
                    ) {
                        break
                    }
                    seenLastIds.add(body.last_id)
                    afterId = body.last_id
                }
                return models
            },
        })
    }

    async sendMessage(req: IMessageRequest): Promise<void> {
        if (req.signal.aborted) {
            throw createAbortError()
        }
        const settings = await getSettings()
        const apiKey = settings.claudeAPIKey
        const apiURL = normalizeClaudeApiUrl(settings.claudeAPIURL)
        const model = req.modelOverride || (await this.getModel())
        const url = urlJoin(apiURL, settings.claudeAPIURLPath)
        const headers = {
            'Content-Type': 'application/json',
            'User-Agent':
                'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.77 Safari/537.36 Edg/91.0.864.41',
            'anthropic-version': '2023-06-01',
            'anthropic-dangerous-direct-browser-access': 'true',
            'anthropic-beta': 'messages-2023-12-15',
            'x-api-key': apiKey,
        }
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        const body: Record<string, any> = {
            model,
            stream: true,
            messages: [
                {
                    role: 'user',
                    content: req.rolePrompt ? req.rolePrompt + '\n\n' + req.commandPrompt : req.commandPrompt,
                },
            ],
        }
        const cachedCapabilities = model ? await getCachedModelCapabilities('Claude', apiURL, apiKey, model) : undefined
        const spec = resolveModelThinkingSpec('Claude', model, cachedCapabilities)
        const maxOutputTokens = cachedCapabilities?.maxOutputTokens

        let thinkingEnabled: boolean
        let requestedLevel: ThinkingLevel
        let legacyBudget: number | undefined

        if (req.thinkingEnabled !== undefined) {
            thinkingEnabled = req.thinkingEnabled
            requestedLevel = req.thinkingLevel ?? settings.claudeThinkingLevel ?? spec.defaultLevel
        } else if (req.thinkingBudget !== undefined) {
            thinkingEnabled = req.thinkingBudget > 0
            legacyBudget = req.thinkingBudget
            requestedLevel = req.thinkingLevel ?? effortForThinkingBudget(req.thinkingBudget)
        } else {
            thinkingEnabled = Boolean(settings.claudeThinking)
            requestedLevel = req.thinkingLevel ?? settings.claudeThinkingLevel ?? spec.defaultLevel
        }

        let perfThinking: string
        if (!spec.supported) {
            body.temperature = 0
            body.max_tokens = capMaxTokens(4096, maxOutputTokens)
            perfThinking = 'unsupported'
        } else if (!thinkingEnabled) {
            if (spec.canDisable) {
                body.temperature = 0
                body.max_tokens = capMaxTokens(4096, maxOutputTokens)
                perfThinking = 'off'
            } else {
                // Models that cannot disable thinking run at their lowest effort when the toggle is off.
                body.output_config = { effort: spec.offLevel }
                body.max_tokens = capMaxTokens(16000, maxOutputTokens)
                perfThinking = `off:${spec.offLevel}`
            }
        } else if (spec.mode === 'adaptive') {
            const effort = clampThinkingLevel(requestedLevel, spec)
            const tierMaxTokens = isStandardAdaptiveTier(effort) ? 32000 : 64000
            body.thinking = { type: 'adaptive' }
            body.output_config = { effort }
            body.max_tokens = capMaxTokens(tierMaxTokens, maxOutputTokens)
            perfThinking = `adaptive:${effort}`
        } else {
            const clamped = clampThinkingLevel(requestedLevel, spec)
            const rawBudget = legacyBudget ?? spec.budgetMap?.[clamped] ?? 10000
            if (typeof maxOutputTokens === 'number' && maxOutputTokens > 0 && maxOutputTokens <= 2048) {
                body.temperature = 0
                body.max_tokens = capMaxTokens(4096, maxOutputTokens)
                perfThinking = 'off:budget-cap'
            } else {
                const budget =
                    typeof maxOutputTokens === 'number' && maxOutputTokens > 2048
                        ? Math.max(1024, Math.min(rawBudget, maxOutputTokens - 1024))
                        : rawBudget
                body.thinking = {
                    type: 'enabled',
                    budget_tokens: budget,
                }
                body.max_tokens = capMaxTokens(Math.max(16384, budget + 4096), maxOutputTokens)
                perfThinking = `budget:${clamped}`
            }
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
                const { type } = resp
                if (type === 'content_block_delta') {
                    const { delta } = resp
                    if (delta.type === 'thinking_delta') {
                        return
                    }
                    const { text } = delta
                    // A thinking block ends with a signature_delta, which carries no text.
                    // Skip empty text_delta chunks so first-token marks only real visible output.
                    if (typeof text !== 'string' || !text) {
                        return
                    }
                    if (!hasFirstToken) {
                        hasFirstToken = true
                        markPerf('first-token')
                    }
                    await req.onMessage({ content: text, role: '' })
                    return
                }
                if (type === 'message_stop') {
                    finished = true
                    req.onFinished('stop')
                    return
                }
                if (type === 'error') {
                    const { error } = resp
                    req.onError('Claude API response: ' + error.message)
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
