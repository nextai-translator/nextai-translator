/* eslint-disable camelcase */
import { isAdaptiveThinkingOnly } from './claude-request'
import {
    IModel,
    IModelCapabilities,
    IModelThinkingSpec,
    isThinkingLevel,
    KnownThinkingLevel,
    ThinkingLevel,
} from './interfaces'

export const KNOWN_THINKING_LEVEL_ORDER: readonly KnownThinkingLevel[] = [
    'minimal',
    'low',
    'medium',
    'high',
    'xhigh',
    'max',
]

const NON_ACTIVE_EFFORT_KEYS = new Set(['supported', 'off', 'none', 'auto'])

const NON_THINKING_SPEC: IModelThinkingSpec = {
    supported: false,
    mode: 'none',
    canDisable: true,
    offLevel: 'off',
    levels: [],
    defaultLevel: 'medium',
}

const CLAUDE_BUDGET_MAP: Partial<Record<ThinkingLevel, number>> = {
    low: 5000,
    medium: 10000,
    high: 20000,
}

const GEMINI_BUDGET_MAP: Partial<Record<ThinkingLevel, number>> = {
    low: 1024,
    medium: 8192,
    high: 24576,
}

export interface IRawGeminiModel {
    name: string
    displayName?: string
    description?: string
    inputTokenLimit?: number
    outputTokenLimit?: number
    supportedGenerationMethods?: string[]
    thinking?: boolean
}

export interface IRawCachedGeminiCapabilities {
    thinking?: boolean
}

export interface IRawCachedClaudeCapabilities {
    maxOutputTokens?: number
    thinking?: {
        supported?: boolean
        types?: {
            adaptive?: boolean
            enabled?: boolean
            disabled?: boolean
        }
    }
    effort?: {
        supported?: boolean
        levels?: ThinkingLevel[]
    }
}

export interface IRawAnthropicCapabilities {
    thinking?: {
        supported?: boolean
        types?: {
            adaptive?: { supported?: boolean }
            enabled?: { supported?: boolean }
            disabled?: { supported?: boolean }
        }
    }
    effort?: {
        supported?: boolean
        [key: string]: unknown
    }
}

export interface IRawAnthropicModel {
    id: string
    display_name?: string
    lifecycle?: string
    max_tokens?: number
    max_output_tokens?: number
    capabilities?: IRawAnthropicCapabilities
}

export function normalizeModelId(id: string | undefined | null): string {
    return (id ?? '')
        .trim()
        .replace(/^models\//i, '')
        .replace(/^anthropic[./]/i, '')
}

export function sortThinkingLevels(levels: readonly ThinkingLevel[]): ThinkingLevel[] {
    const seen = new Set<string>()
    const known: KnownThinkingLevel[] = []
    const unknown: ThinkingLevel[] = []

    for (const level of levels) {
        if (!isThinkingLevel(level) || NON_ACTIVE_EFFORT_KEYS.has(level) || seen.has(level)) {
            continue
        }
        seen.add(level)
        if (KNOWN_THINKING_LEVEL_ORDER.includes(level as KnownThinkingLevel)) {
            known.push(level as KnownThinkingLevel)
        } else {
            unknown.push(level)
        }
    }

    known.sort((a, b) => KNOWN_THINKING_LEVEL_ORDER.indexOf(a) - KNOWN_THINKING_LEVEL_ORDER.indexOf(b))
    return [...known, ...unknown]
}

export function formatThinkingLevelLabel(level: ThinkingLevel, t: (key: string) => string): string {
    switch (level) {
        case 'auto':
            return t('Provider default')
        case 'minimal':
            return t('Minimal')
        case 'low':
            return t('Low')
        case 'medium':
            return t('Medium')
        case 'high':
            return t('High')
        case 'xhigh':
            return t('Extra high')
        case 'max':
            return t('Maximum')
        default: {
            const readable = level.replace(/[-_]+/g, ' ').trim()
            if (!readable) {
                return level
            }
            return readable.charAt(0).toUpperCase() + readable.slice(1)
        }
    }
}

export function clampThinkingLevel(
    level: ThinkingLevel | undefined,
    spec: Pick<IModelThinkingSpec, 'levels' | 'defaultLevel'>
): ThinkingLevel {
    if (!spec.levels.length) {
        return spec.defaultLevel
    }
    if (!level || NON_ACTIVE_EFFORT_KEYS.has(level)) {
        return spec.defaultLevel
    }
    if (spec.levels.includes(level)) {
        return level
    }

    const targetRank = KNOWN_THINKING_LEVEL_ORDER.indexOf(level as KnownThinkingLevel)
    if (targetRank === -1) {
        return spec.defaultLevel
    }

    let bestLower: { level: ThinkingLevel; rank: number } | undefined
    let bestHigher: { level: ThinkingLevel; rank: number } | undefined
    for (const candidate of spec.levels) {
        const rank = KNOWN_THINKING_LEVEL_ORDER.indexOf(candidate as KnownThinkingLevel)
        if (rank === -1) {
            continue
        }
        if (rank <= targetRank && (!bestLower || rank > bestLower.rank)) {
            bestLower = { level: candidate, rank }
        } else if (rank > targetRank && (!bestHigher || rank < bestHigher.rank)) {
            bestHigher = { level: candidate, rank }
        }
    }

    return bestLower?.level ?? bestHigher?.level ?? spec.defaultLevel
}

export function isClaudeRetiredModel(raw: Pick<IRawAnthropicModel, 'id' | 'lifecycle'>): boolean {
    if (typeof raw.lifecycle === 'string' && raw.lifecycle.trim().length > 0) {
        return raw.lifecycle.trim().toLowerCase() === 'retired'
    }
    const normalized = normalizeModelId(raw.id)
    return /^claude-(?:2(?:$|[.-])|instant-|3-sonnet-|3-opus-)/i.test(normalized)
}

function resolveClaudeDefaultLevel(modelId: string): ThinkingLevel {
    const normalized = normalizeModelId(modelId)
    if (/^claude-(?:opus-(?:4[.-][7-9]|[5-9](?!\d))|sonnet-5[.-]5(?!\d))/i.test(normalized)) {
        return 'high'
    }
    return 'medium'
}

export function resolveClaudeThinkingSpecFallback(modelId: string): IModelThinkingSpec {
    const normalized = normalizeModelId(modelId)

    // Claude 3.5 and Claude 3 Haiku/Sonnet/Opus do not support extended thinking.
    if (/^claude-3(?:[.-]5(?=$|[.-])|-haiku(?=$|[.-])|-sonnet(?=$|[.-])|-opus(?=$|[.-]))/i.test(normalized)) {
        return NON_THINKING_SPEC
    }

    if (isAdaptiveThinkingOnly(modelId)) {
        return {
            supported: true,
            mode: 'adaptive',
            canDisable: false,
            offLevel: 'low',
            levels: ['low', 'medium', 'high', 'xhigh', 'max'],
            defaultLevel: resolveClaudeDefaultLevel(modelId),
        }
    }

    if (/^claude-(?:opus|sonnet)-4[.-]6(?=$|[-.@])/i.test(normalized)) {
        return {
            supported: true,
            mode: 'adaptive',
            canDisable: true,
            offLevel: 'off',
            levels: ['low', 'medium', 'high', 'max'],
            defaultLevel: 'medium',
        }
    }

    // Claude 3.7 Sonnet, Claude 4 / 4.5, and unknown custom gateway IDs use legacy budget mode.
    return {
        supported: true,
        mode: 'budget',
        canDisable: true,
        offLevel: 'off',
        levels: ['low', 'medium', 'high'],
        defaultLevel: 'medium',
        budgetMap: CLAUDE_BUDGET_MAP,
    }
}

export function parseAnthropicModelCapabilities(raw: IRawAnthropicModel): IModelCapabilities {
    const rawMaxOutput = raw.max_tokens ?? raw.max_output_tokens
    const maxOutputTokens = typeof rawMaxOutput === 'number' && rawMaxOutput > 0 ? rawMaxOutput : undefined

    const thinkingCaps = raw.capabilities?.thinking
    const effortCaps = raw.capabilities?.effort

    let thinking: IModelThinkingSpec
    if (!thinkingCaps || typeof thinkingCaps.supported !== 'boolean') {
        thinking = resolveClaudeThinkingSpecFallback(raw.id)
    } else if (!thinkingCaps.supported) {
        thinking = NON_THINKING_SPEC
    } else {
        const types = thinkingCaps.types
        const rejectsTemperature = isAdaptiveThinkingOnly(raw.id)
        // Claude 4.7+/5.x models reject temperature: 0 and budget thinking with HTTP 400 even when
        // /v1/models reports thinking.types.disabled.supported: true, so always keep them in adaptive
        // mode and use low effort when thinking is toggled off.
        const isAdaptive =
            rejectsTemperature ||
            types?.adaptive?.supported === true ||
            (effortCaps?.supported === true && types?.enabled?.supported !== true)
        const canDisable = rejectsTemperature
            ? false
            : typeof types?.disabled?.supported === 'boolean'
            ? types.disabled.supported
            : true

        if (isAdaptive) {
            const discoveredLevels: ThinkingLevel[] = []
            if (effortCaps?.supported === true) {
                for (const [key, entry] of Object.entries(effortCaps)) {
                    if (
                        !NON_ACTIVE_EFFORT_KEYS.has(key) &&
                        isThinkingLevel(key) &&
                        entry !== null &&
                        typeof entry === 'object' &&
                        (entry as { supported?: unknown }).supported === true
                    ) {
                        discoveredLevels.push(key)
                    }
                }
            }
            const fallback = resolveClaudeThinkingSpecFallback(raw.id)
            const levels =
                discoveredLevels.length > 0
                    ? sortThinkingLevels(discoveredLevels)
                    : fallback.levels.length > 0
                    ? fallback.levels
                    : ['low', 'medium', 'high']
            const offLevel: IModelThinkingSpec['offLevel'] = canDisable
                ? 'off'
                : levels.includes('minimal')
                ? 'minimal'
                : 'low'
            const preferredDefault = resolveClaudeDefaultLevel(raw.id)
            const defaultLevel = clampThinkingLevel(preferredDefault, {
                levels,
                defaultLevel: levels[0] ?? 'medium',
            })
            thinking = {
                supported: true,
                mode: 'adaptive',
                canDisable,
                offLevel,
                levels,
                defaultLevel,
            }
        } else {
            thinking = {
                supported: true,
                mode: 'budget',
                canDisable,
                offLevel: canDisable ? 'off' : 'low',
                levels: ['low', 'medium', 'high'],
                defaultLevel: 'medium',
                budgetMap: CLAUDE_BUDGET_MAP,
            }
        }
    }

    return {
        ...(maxOutputTokens !== undefined ? { maxOutputTokens } : {}),
        thinking,
    }
}

export function extractClaudeCachedFacts(raw: IRawAnthropicModel): IRawCachedClaudeCapabilities | undefined {
    const rawMaxOutput = raw.max_tokens ?? raw.max_output_tokens
    const maxOutputTokens =
        typeof rawMaxOutput === 'number' && Number.isFinite(rawMaxOutput) && rawMaxOutput > 0 ? rawMaxOutput : undefined

    const thinkingCaps = raw.capabilities?.thinking
    let thinking: IRawCachedClaudeCapabilities['thinking']
    if (thinkingCaps && typeof thinkingCaps === 'object') {
        const typesCaps = thinkingCaps.types
        const types: NonNullable<NonNullable<IRawCachedClaudeCapabilities['thinking']>['types']> = {}
        if (typeof typesCaps?.adaptive?.supported === 'boolean') {
            types.adaptive = typesCaps.adaptive.supported
        }
        if (typeof typesCaps?.enabled?.supported === 'boolean') {
            types.enabled = typesCaps.enabled.supported
        }
        if (typeof typesCaps?.disabled?.supported === 'boolean') {
            types.disabled = typesCaps.disabled.supported
        }
        const hasSupported = typeof thinkingCaps.supported === 'boolean'
        const hasTypes = Object.keys(types).length > 0
        if (hasSupported || hasTypes) {
            thinking = {
                ...(hasSupported ? { supported: thinkingCaps.supported } : {}),
                ...(hasTypes ? { types } : {}),
            }
        }
    }

    const effortCaps = raw.capabilities?.effort
    let effort: IRawCachedClaudeCapabilities['effort']
    if (effortCaps && typeof effortCaps === 'object') {
        const hasSupported = typeof effortCaps.supported === 'boolean'
        const discoveredLevels: ThinkingLevel[] = []
        if (effortCaps.supported === true) {
            for (const [key, entry] of Object.entries(effortCaps)) {
                if (
                    !NON_ACTIVE_EFFORT_KEYS.has(key) &&
                    isThinkingLevel(key) &&
                    entry !== null &&
                    typeof entry === 'object' &&
                    (entry as { supported?: unknown }).supported === true
                ) {
                    discoveredLevels.push(key)
                }
            }
        }
        const levels = discoveredLevels.length > 0 ? sortThinkingLevels(discoveredLevels) : undefined
        if (hasSupported || levels) {
            effort = {
                ...(hasSupported ? { supported: effortCaps.supported } : {}),
                ...(levels ? { levels } : {}),
            }
        }
    }

    if (maxOutputTokens === undefined && !thinking && !effort) {
        return undefined
    }

    return {
        ...(maxOutputTokens !== undefined ? { maxOutputTokens } : {}),
        ...(thinking ? { thinking } : {}),
        ...(effort ? { effort } : {}),
    }
}

export function deriveClaudeCapabilitiesFromFacts(
    modelId: string,
    facts?: IRawCachedClaudeCapabilities
): IModelCapabilities | undefined {
    if (!facts || typeof facts !== 'object') {
        return undefined
    }
    const maxOutputTokens =
        typeof facts.maxOutputTokens === 'number' && Number.isFinite(facts.maxOutputTokens) && facts.maxOutputTokens > 0
            ? facts.maxOutputTokens
            : undefined

    let thinking: IRawAnthropicCapabilities['thinking']
    if (facts.thinking && typeof facts.thinking === 'object') {
        const types: NonNullable<NonNullable<IRawAnthropicCapabilities['thinking']>['types']> = {}
        if (typeof facts.thinking.types?.adaptive === 'boolean') {
            types.adaptive = { supported: facts.thinking.types.adaptive }
        }
        if (typeof facts.thinking.types?.enabled === 'boolean') {
            types.enabled = { supported: facts.thinking.types.enabled }
        }
        if (typeof facts.thinking.types?.disabled === 'boolean') {
            types.disabled = { supported: facts.thinking.types.disabled }
        }
        const hasSupported = typeof facts.thinking.supported === 'boolean'
        const hasTypes = Object.keys(types).length > 0
        if (hasSupported || hasTypes) {
            thinking = {
                ...(hasSupported ? { supported: facts.thinking.supported } : {}),
                ...(hasTypes ? { types } : {}),
            }
        }
    }

    let effort: IRawAnthropicCapabilities['effort']
    if (facts.effort && typeof facts.effort === 'object') {
        const hasSupported = typeof facts.effort.supported === 'boolean'
        const validLevels = Array.isArray(facts.effort.levels) ? sortThinkingLevels(facts.effort.levels) : []
        if (hasSupported || validLevels.length > 0) {
            const effortObj: Record<string, unknown> = Object.create(null)
            if (hasSupported) {
                effortObj.supported = facts.effort.supported
            }
            for (const level of validLevels) {
                effortObj[level] = { supported: true }
            }
            effort = effortObj as IRawAnthropicCapabilities['effort']
        }
    }

    if (maxOutputTokens === undefined && !thinking && !effort) {
        return undefined
    }

    const raw: IRawAnthropicModel = {
        id: modelId,
        ...(maxOutputTokens !== undefined ? { max_tokens: maxOutputTokens } : {}),
        ...(thinking || effort
            ? {
                  capabilities: {
                      ...(thinking ? { thinking } : {}),
                      ...(effort ? { effort } : {}),
                  },
              }
            : {}),
    }

    return parseAnthropicModelCapabilities(raw)
}

// Built-in model lists: a snapshot of the live lists taken on 2026-12-08. A provider shows its list until a
// live one can be fetched: no API key yet, an unsaved API URL, or (Claude) a proxy without a models endpoint.
// The first entry is the model a new user starts with. Refresh them when providers ship or retire models.
const CLAUDE_FALLBACK_RAW_MODELS: { id: string; name: string }[] = [
    { id: 'claude-opus-5-5', name: 'Claude Opus 5.5' },
    { id: 'claude-fable-5-2', name: 'Claude Fable 5.2' },
    { id: 'claude-haiku-5-5', name: 'Claude Haiku 5.5' },
    { id: 'claude-sonnet-5-5', name: 'Claude Sonnet 5.5' },
    { id: 'claude-fable-5-1', name: 'Claude Fable 5.1' },
    { id: 'claude-opus-5', name: 'Claude Opus 5' },
    { id: 'claude-sonnet-5', name: 'Claude Sonnet 5' },
    { id: 'claude-fable-5', name: 'Claude Fable 5' },
    { id: 'claude-opus-4-8', name: 'Claude Opus 4.8' },
    { id: 'claude-opus-4-7', name: 'Claude Opus 4.7' },
    { id: 'claude-sonnet-4-6', name: 'Claude Sonnet 4.6' },
    { id: 'claude-opus-4-6', name: 'Claude Opus 4.6' },
    { id: 'claude-opus-4-5-20251101', name: 'Claude Opus 4.5' },
    { id: 'claude-haiku-4-5-20251001', name: 'Claude Haiku 4.5' },
]

export const CLAUDE_FALLBACK_MODELS: IModel[] = CLAUDE_FALLBACK_RAW_MODELS.map(({ id, name }) => ({
    id,
    name,
    capabilities: parseAnthropicModelCapabilities({ id }),
}))

// Named by ID, as the picker names any model that has no display name. `gemini-2.5-flash-lite` is left out:
// the API still lists it but rejects it for new users.
export const GEMINI_FALLBACK_MODELS: IModel[] = [
    'gemini-flash-latest',
    'gemini-flash-lite-latest',
    'gemini-pro-latest',
    'gemma-4-26b-a4b-it',
    'gemma-4-31b-it',
    'gemini-3-flash-preview',
    'gemini-3.1-pro-preview',
    'gemini-3.1-flash-lite',
    'gemini-3.5-flash-lite',
    'gemini-3.6-flash',
    'gemini-3.8-flash',
    'gemini-4-carbon',
    'gemini-4-hydrogen',
    'gemini-4-neon',
].map((id) => ({ id, name: id }))

const GEMINI_NON_CHAT_PATTERN =
    /(?:nano-banana|imagen|-image(?=$|[-_.])|image-generation|-tts(?=$|[-_.])|-live(?=$|[-_.])|veo|lyria|native-audio|embedding|(?:^|[-_.])aqa(?=$|[-_.])|robotics|computer-use|deep-research|omni|(?:^|[-_.])genie(?=$|[-_.])|transcribe|antigravity|(?:^|[-_.])decision(?=$|[-_.])|-customtools(?=$|[-_.]))/i

// Excludes officially deprecated, shut-down, or auto-routed Gemini model IDs while keeping
// non-deprecated `gemini-2.5-flash-lite` selectable for existing 2.5 users.
const GEMINI_DEPRECATED_ID_PATTERN =
    /^(?:gemini-1(?:\.\d+)?(?=$|[-.])|gemini-2\.0(?=$|[-.])|gemini-2\.5-(?:pro(?=$|[-.])|flash(?!-lite(?=$|[-.]))(?=$|[-.])|flash-lite-preview(?=$|[-.]))|gemini-3-pro-preview(?=$|[-.])|gemini-3\.1-flash-lite-preview(?=$|[-.])|gemini-3\.5-flash(?!-lite)(?=$|[-.])|gemini-3\.7-flash(?=$|[-.])|gemini-4-argon(?=$|[-.])|gemini-exp(?=$|[-.])|gemma-2(?=$|[-.])|gemini-(?:pro(?:-vision)?(?:-\d+)?|ultra(?:-\d+)?)$)/i

const GEMINI_NON_THINKING_MODALITY_PATTERN =
    /(?:-tts|-live|native-audio|embedding|imagen|veo|lyria|nano-banana|computer-use|deep-research|omni|transcribe|antigravity)(?=$|[-_.])|(?:^|[-_.])(?:aqa|genie|decision)(?=$|[-_.])/i

const GEMINI_LEGACY_NON_THINKING_PATTERN =
    /^(?:gemini-1(?:\.\d+)?(?=$|[-.])|gemini-2\.0(?=$|[-.])|gemma-[123](?=$|[-.])|gemini-(?:pro(?:-vision)?(?:-\d+)?|ultra(?:-\d+)?)$)/i

export function isGeminiChatModel(raw: Pick<IRawGeminiModel, 'name' | 'supportedGenerationMethods'>): boolean {
    const normalized = normalizeModelId(raw.name)
    if (!normalized) {
        return false
    }
    if (Array.isArray(raw.supportedGenerationMethods) && !raw.supportedGenerationMethods.includes('generateContent')) {
        return false
    }
    return !GEMINI_NON_CHAT_PATTERN.test(normalized)
}

export function isGeminiDeprecatedModel(raw: Pick<IRawGeminiModel, 'name'>): boolean {
    return GEMINI_DEPRECATED_ID_PATTERN.test(normalizeModelId(raw.name))
}

export function resolveGeminiThinkingSpecFallback(modelId: string): IModelThinkingSpec {
    const normalized = normalizeModelId(modelId)
    if (!normalized) {
        return NON_THINKING_SPEC
    }
    if (GEMINI_NON_THINKING_MODALITY_PATTERN.test(normalized) || GEMINI_LEGACY_NON_THINKING_PATTERN.test(normalized)) {
        return NON_THINKING_SPEC
    }
    if (/^gemma-4(?=$|[-.])/i.test(normalized)) {
        return {
            supported: true,
            mode: 'level',
            canDisable: false,
            offLevel: 'minimal',
            levels: ['high'],
            defaultLevel: 'high',
        }
    }
    if (/^gemini-4-(?:neon|hydrogen)(?=$|[-.])/i.test(normalized)) {
        return {
            supported: true,
            mode: 'level',
            canDisable: false,
            offLevel: 'low',
            levels: ['low', 'medium', 'high', 'xhigh'],
            defaultLevel: 'high',
        }
    }
    if (/^gemini-4(?=$|[-.])/i.test(normalized)) {
        return {
            supported: true,
            mode: 'level',
            canDisable: false,
            offLevel: 'low',
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'medium',
        }
    }
    if (/^gemini-3-pro(?=$|[-.])/i.test(normalized)) {
        return {
            supported: true,
            mode: 'level',
            canDisable: false,
            offLevel: 'low',
            levels: ['low', 'high'],
            defaultLevel: 'high',
        }
    }
    if (/^gemini-3\.1-pro(?=$|[-.])/i.test(normalized)) {
        return {
            supported: true,
            mode: 'level',
            canDisable: false,
            offLevel: 'low',
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'high',
        }
    }
    if (
        /^gemini-(?:3\.6-flash|3\.5-flash(?:-lite)?|3\.1-flash-lite|3-flash|flash-lite-latest)(?=$|[-.])|(?:^|-)robotics-er-2(?=$|[-.])/i.test(
            normalized
        )
    ) {
        const isHighDefault = /^gemini-3-flash(?=$|[-.])|(?:^|-)robotics-er-2(?=$|[-.])/i.test(normalized)
        return {
            supported: true,
            mode: 'level',
            canDisable: false,
            offLevel: 'minimal',
            levels: ['low', 'medium', 'high'],
            defaultLevel: isHighDefault ? 'high' : 'medium',
        }
    }
    if (/^gemini-(?:flash-latest|pro-latest)(?=$|[-.])|^gemini-(?:[3-9]|\d{2,})(?=$|[-.])/i.test(normalized)) {
        return {
            supported: true,
            mode: 'level',
            canDisable: false,
            offLevel: 'low',
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'medium',
        }
    }
    if (/^gemini-2\.5(?=$|[-.])/i.test(normalized)) {
        const isPro = /-pro(?=$|[-.:])/i.test(normalized)
        return {
            supported: true,
            mode: 'budget',
            canDisable: !isPro,
            offLevel: isPro ? 'low' : 'off',
            offBudget: isPro ? 128 : 0,
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'medium',
            budgetMap: GEMINI_BUDGET_MAP,
        }
    }
    return NON_THINKING_SPEC
}

export function parseGeminiModelCapabilities(
    raw: IRawGeminiModel,
    options?: { apiReportsThinking?: boolean }
): IModelCapabilities {
    const thinkingUnsupportedByApi =
        raw.thinking === false || (options?.apiReportsThinking === true && raw.thinking !== true)
    const thinking = thinkingUnsupportedByApi ? NON_THINKING_SPEC : resolveGeminiThinkingSpecFallback(raw.name)

    return {
        thinking,
    }
}

export function extractGeminiCachedFacts(
    raw: IRawGeminiModel,
    options?: { apiReportsThinking?: boolean }
): IRawCachedGeminiCapabilities | undefined {
    if (raw.thinking === true) {
        return { thinking: true }
    }
    if (raw.thinking === false || options?.apiReportsThinking === true) {
        return { thinking: false }
    }
    return undefined
}

export function deriveGeminiCapabilitiesFromFacts(
    modelId: string,
    facts?: IRawCachedGeminiCapabilities
): IModelCapabilities | undefined {
    if (!facts || typeof facts !== 'object' || typeof facts.thinking !== 'boolean') {
        return undefined
    }
    return parseGeminiModelCapabilities({ name: modelId, thinking: facts.thinking })
}

export function resolveModelThinkingSpec(
    provider: string,
    modelId: string,
    cachedCapabilities?: IModelCapabilities
): IModelThinkingSpec {
    if (cachedCapabilities?.thinking) {
        return cachedCapabilities.thinking
    }
    if (provider === 'Claude') {
        return resolveClaudeThinkingSpecFallback(modelId)
    }
    if (provider === 'Gemini') {
        return resolveGeminiThinkingSpecFallback(modelId)
    }
    return NON_THINKING_SPEC
}

export function resolveActionThinking(
    action: { thinking?: boolean; thinkingLevel?: ThinkingLevel } | undefined,
    provider: string
): { thinkingEnabled?: boolean; thinkingLevel?: ThinkingLevel } {
    if (!action) {
        return {}
    }
    if (provider === 'Claude') {
        return {
            thinkingEnabled: action.thinking,
            thinkingLevel: action.thinkingLevel,
        }
    }
    // Ignore the legacy `{ thinking: false, thinkingLevel: <defined> }` bug signature.
    if (action.thinking === false && action.thinkingLevel !== undefined) {
        return {}
    }
    return {
        thinkingEnabled: action.thinking,
        thinkingLevel: action.thinkingLevel,
    }
}

export interface IThinkingCacheSettings {
    thinkingEnabled?: boolean
    claudeThinking?: boolean
    claudeThinkingLevel?: ThinkingLevel
    geminiThinkingLevel?: ThinkingLevel
    miniMaxM4ThinkingLevel?: string
}

export function buildTranslationThinkingCacheKey(
    action: { thinking?: boolean; thinkingLevel?: ThinkingLevel } | undefined,
    provider: string,
    model: string | undefined,
    settings: IThinkingCacheSettings
): string {
    if (provider === 'Claude') {
        const actionThinking = resolveActionThinking(action, 'Claude')
        const enabled = Boolean(actionThinking.thinkingEnabled ?? settings.claudeThinking)
        const level = enabled ? actionThinking.thinkingLevel ?? settings.claudeThinkingLevel ?? '' : ''
        return `thinking=${enabled ? '1' : '0'}:${level}`
    }
    if (provider === 'Gemini') {
        const actionThinking = resolveActionThinking(action, 'Gemini')
        const enabled = Boolean(actionThinking.thinkingEnabled ?? settings.thinkingEnabled)
        const level = enabled ? actionThinking.thinkingLevel ?? settings.geminiThinkingLevel ?? '' : ''
        return `thinking=${enabled ? '1' : '0'}:${level}`
    }
    if (provider === 'MiniMax' && model === 'MiniMax-M4') {
        return `thinking=m4:${settings.miniMaxM4ThinkingLevel ?? 'auto'}`
    }
    return `thinking=${settings.thinkingEnabled ? '1' : '0'}`
}
