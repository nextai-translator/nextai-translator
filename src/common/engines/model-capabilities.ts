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

export interface IRawAnthropicCapabilities {
    thinking?: {
        supported?: boolean
        types?: {
            adaptive?: { supported?: boolean }
            enabled?: { supported?: boolean }
            disabled?: { supported?: boolean }
            between_tools?: { supported?: boolean }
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
    max_input_tokens?: number
    max_tokens?: number
    max_output_tokens?: number
    capabilities?: IRawAnthropicCapabilities
}

export function normalizeModelId(id: string): string {
    return id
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
    const lifecycle = typeof raw.lifecycle === 'string' ? raw.lifecycle.trim().toLowerCase() : undefined
    const retired = isClaudeRetiredModel(raw)
    const deprecated = lifecycle === 'deprecated'
    const maxInputTokens =
        typeof raw.max_input_tokens === 'number' && raw.max_input_tokens > 0 ? raw.max_input_tokens : undefined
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
        const isAdaptive =
            types?.adaptive?.supported === true ||
            (effortCaps?.supported === true && types?.enabled?.supported !== true)
        const canDisable =
            typeof types?.disabled?.supported === 'boolean' ? types.disabled.supported : !isAdaptiveThinkingOnly(raw.id)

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
        chat: true,
        deprecated: deprecated || undefined,
        retired: retired || undefined,
        maxInputTokens,
        maxOutputTokens,
        thinking,
    }
}

const CLAUDE_FALLBACK_RAW_MODELS: { id: string; name: string }[] = [
    { id: 'claude-opus-5-5', name: 'Claude Opus 5.5' },
    { id: 'claude-sonnet-5-5', name: 'Claude Sonnet 5.5' },
    { id: 'claude-haiku-5-5', name: 'Claude Haiku 5.5' },
    { id: 'claude-opus-4-6', name: 'Claude Opus 4.6' },
    { id: 'claude-sonnet-4-6', name: 'Claude Sonnet 4.6' },
    { id: 'claude-haiku-4-5-20251001', name: 'Claude Haiku 4.5' },
    { id: 'claude-sonnet-4-20250514', name: 'Claude Sonnet 4' },
    { id: 'claude-3-7-sonnet-20250219', name: 'Claude 3.7 Sonnet' },
    { id: 'claude-3-5-sonnet-20241022', name: 'Claude 3.5 Sonnet' },
    { id: 'claude-3-5-haiku-20241022', name: 'Claude 3.5 Haiku' },
]

export const CLAUDE_FALLBACK_MODELS: IModel[] = CLAUDE_FALLBACK_RAW_MODELS.map(({ id, name }) => ({
    id,
    name,
    capabilities: parseAnthropicModelCapabilities({ id }),
}))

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
    // Future Gemini/OpenAI phases: ignore legacy `{ thinking: false, thinkingLevel: <defined> }` bug signature.
    if (action.thinking === false && action.thinkingLevel !== undefined) {
        return {}
    }
    return {
        thinkingEnabled: action.thinking,
        thinkingLevel: action.thinkingLevel,
    }
}
