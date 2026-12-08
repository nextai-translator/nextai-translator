/* eslint-disable camelcase */
import { describe, expect, it } from 'vitest'
import { isThinkingLevel } from './interfaces'
import {
    buildTranslationThinkingCacheKey,
    clampThinkingLevel,
    deriveClaudeCapabilitiesFromFacts,
    deriveGeminiCapabilitiesFromFacts,
    extractClaudeCachedFacts,
    extractGeminiCachedFacts,
    formatThinkingLevelLabel,
    IRawAnthropicModel,
    isClaudeRetiredModel,
    isGeminiChatModel,
    isGeminiDeprecatedModel,
    normalizeModelId,
    parseAnthropicModelCapabilities,
    parseGeminiModelCapabilities,
    resolveActionThinking,
    resolveClaudeThinkingSpecFallback,
    resolveGeminiThinkingSpecFallback,
    resolveModelThinkingSpec,
    sortThinkingLevels,
} from './model-capabilities'

describe('isThinkingLevel', () => {
    it.each(['minimal', 'low', 'medium', 'high', 'xhigh', 'max', 'ultra', 'super_high', 'tier-2'])(
        'accepts valid dynamic level %s',
        (level) => {
            expect(isThinkingLevel(level)).toBe(true)
        }
    )

    it.each(['', 'HIGH', '2high', 'has space', 'foo.bar', 'a'.repeat(33), null, undefined, 123])(
        'rejects invalid level %j',
        (value) => {
            expect(isThinkingLevel(value)).toBe(false)
        }
    )
})

describe('model-capabilities helpers', () => {
    it('normalizes gateway prefixes', () => {
        expect(normalizeModelId('models/gemini-4-neon')).toBe('gemini-4-neon')
        expect(normalizeModelId('anthropic.claude-opus-4-6')).toBe('claude-opus-4-6')
        expect(normalizeModelId('anthropic/claude-opus-4.7')).toBe('claude-opus-4.7')
    })

    it('sorts known levels canonically and preserves API order for unknown dynamic levels', () => {
        expect(sortThinkingLevels(['ultra', 'high', 'low', 'extreme', 'minimal', 'low', 'off', 'auto'])).toEqual([
            'minimal',
            'low',
            'high',
            'ultra',
            'extreme',
        ])
    })

    it('formats known labels via i18n, title-cases dynamic tiers, and is prototype-safe', () => {
        const t = (key: string) => `tr:${key}`
        expect(formatThinkingLevelLabel('minimal', t)).toBe('tr:Minimal')
        expect(formatThinkingLevelLabel('xhigh', t)).toBe('tr:Extra high')
        expect(formatThinkingLevelLabel('max', t)).toBe('tr:Maximum')
        expect(formatThinkingLevelLabel('ultra', t)).toBe('Ultra')
        expect(formatThinkingLevelLabel('super_high', t)).toBe('Super high')
        expect(formatThinkingLevelLabel('very-high', t)).toBe('Very high')
        // Prototype property names must not resolve Object.prototype methods.
        expect(formatThinkingLevelLabel('constructor', t)).toBe('Constructor')
        expect(formatThinkingLevelLabel('toString', t)).toBe('ToString')
    })

    it('clamps levels cleanly across known and unknown dynamic tiers', () => {
        const claude46Spec = { levels: ['low', 'medium', 'high', 'max'], defaultLevel: 'medium' }
        expect(clampThinkingLevel('xhigh', claude46Spec)).toBe('high')
        expect(clampThinkingLevel('max', claude46Spec)).toBe('max')
        expect(clampThinkingLevel('minimal', claude46Spec)).toBe('low')
        expect(clampThinkingLevel('ultra', claude46Spec)).toBe('medium')
        expect(clampThinkingLevel(undefined, claude46Spec)).toBe('medium')
        expect(clampThinkingLevel('auto', claude46Spec)).toBe('medium')
        expect(clampThinkingLevel('off', claude46Spec)).toBe('medium')

        const dynamicSpec = { levels: ['low', 'medium', 'high', 'ultra'], defaultLevel: 'medium' }
        expect(clampThinkingLevel('ultra', dynamicSpec)).toBe('ultra')
        expect(clampThinkingLevel('max', dynamicSpec)).toBe('high')
    })
})

describe('Claude lifecycle & capability parsing', () => {
    it('excludes only retired models and retains active and deprecated models', () => {
        expect(isClaudeRetiredModel({ id: 'claude-3-7-sonnet-20250219', lifecycle: 'deprecated' })).toBe(false)
        expect(isClaudeRetiredModel({ id: 'claude-opus-5-5', lifecycle: 'active' })).toBe(false)
        expect(isClaudeRetiredModel({ id: 'claude-3-5-sonnet-20240620', lifecycle: 'retired' })).toBe(true)
        // Fallback when a proxy omits lifecycle
        expect(isClaudeRetiredModel({ id: 'claude-2.1' })).toBe(true)
        expect(isClaudeRetiredModel({ id: 'claude-instant-1.2' })).toBe(true)
        expect(isClaudeRetiredModel({ id: 'claude-3-sonnet-20240229' })).toBe(true)
        expect(isClaudeRetiredModel({ id: 'claude-3-opus-20240229' })).toBe(true)
        expect(isClaudeRetiredModel({ id: 'claude-3-5-haiku-20241022' })).toBe(false)
    })

    it('dynamically discovers future effort tiers from native Anthropic capabilities', () => {
        const caps = parseAnthropicModelCapabilities({
            id: 'claude-opus-6-0',
            lifecycle: 'active',
            max_tokens: 128000,
            capabilities: {
                thinking: {
                    supported: true,
                    types: {
                        adaptive: { supported: true },
                        disabled: { supported: false },
                    },
                },
                effort: {
                    supported: true,
                    ultra: { supported: true },
                    low: { supported: true },
                    high: { supported: true },
                    medium: { supported: false },
                    none: { supported: true },
                    off: { supported: true },
                    auto: { supported: true },
                },
            },
        })

        expect(caps.maxOutputTokens).toBe(128000)
        expect(caps.thinking).toEqual({
            supported: true,
            mode: 'adaptive',
            canDisable: false,
            offLevel: 'low',
            levels: ['low', 'high', 'ultra'],
            defaultLevel: 'high',
        })
    })

    it.each(['claude-opus-4-7', 'claude-opus-4-8', 'claude-opus-5', 'claude-sonnet-5', 'claude-haiku-5-5'])(
        'keeps %s adaptive with canDisable: false even when API reports disabled.supported: true or enabled.supported: true',
        (id) => {
            const withDisabled = parseAnthropicModelCapabilities({
                id,
                capabilities: {
                    thinking: {
                        supported: true,
                        types: {
                            adaptive: { supported: true },
                            disabled: { supported: true },
                        },
                    },
                    effort: {
                        supported: true,
                        low: { supported: true },
                        medium: { supported: true },
                        high: { supported: true },
                    },
                },
            })
            expect(withDisabled.thinking).toMatchObject({
                supported: true,
                mode: 'adaptive',
                canDisable: false,
                offLevel: 'low',
            })

            const withLegacyEnabled = parseAnthropicModelCapabilities({
                id,
                capabilities: {
                    thinking: {
                        supported: true,
                        types: {
                            enabled: { supported: true },
                            disabled: { supported: true },
                        },
                    },
                },
            })
            expect(withLegacyEnabled.thinking).toMatchObject({
                supported: true,
                mode: 'adaptive',
                canDisable: false,
                offLevel: 'low',
            })
        }
    )

    it('ignores nested effort entries when effort.supported is false', () => {
        const caps = parseAnthropicModelCapabilities({
            id: 'claude-opus-4-6',
            capabilities: {
                thinking: {
                    supported: true,
                    types: {
                        adaptive: { supported: true },
                        disabled: { supported: true },
                    },
                },
                effort: {
                    supported: false,
                    ultra: { supported: true },
                },
            },
        })

        expect(caps.thinking?.levels).toEqual(['low', 'medium', 'high', 'max'])
        expect(caps.thinking?.levels).not.toContain('ultra')
    })

    it('picks minimal as offLevel when a mandatory-thinking model supports both minimal and low', () => {
        const caps = parseAnthropicModelCapabilities({
            id: 'claude-fast-6',
            capabilities: {
                thinking: {
                    supported: true,
                    types: { adaptive: { supported: true }, disabled: { supported: false } },
                },
                effort: {
                    supported: true,
                    minimal: { supported: true },
                    low: { supported: true },
                    high: { supported: true },
                },
            },
        })
        expect(caps.thinking?.offLevel).toBe('minimal')
        expect(caps.thinking?.levels).toEqual(['minimal', 'low', 'high'])
    })

    it('marks thinking unsupported when API explicitly returns thinking.supported: false', () => {
        const caps = parseAnthropicModelCapabilities({
            id: 'claude-custom-fast',
            capabilities: {
                thinking: { supported: false },
            },
        })
        expect(caps.thinking?.supported).toBe(false)
        expect(caps.thinking?.mode).toBe('none')
    })

    it('resolves family fallbacks cleanly across Claude generations and gateway prefixes', () => {
        expect(resolveClaudeThinkingSpecFallback('claude-opus-5-5')).toMatchObject({
            supported: true,
            mode: 'adaptive',
            canDisable: false,
            offLevel: 'low',
            levels: ['low', 'medium', 'high', 'xhigh', 'max'],
            defaultLevel: 'high',
        })
        expect(resolveClaudeThinkingSpecFallback('claude-sonnet-5-5').defaultLevel).toBe('high')
        expect(resolveClaudeThinkingSpecFallback('claude-haiku-5-5').defaultLevel).toBe('medium')
        expect(resolveClaudeThinkingSpecFallback('anthropic/claude-opus-4.7')).toMatchObject({
            mode: 'adaptive',
            canDisable: false,
            defaultLevel: 'high',
        })
        expect(resolveClaudeThinkingSpecFallback('claude-opus-4-6')).toMatchObject({
            supported: true,
            mode: 'adaptive',
            canDisable: true,
            offLevel: 'off',
            levels: ['low', 'medium', 'high', 'max'],
            defaultLevel: 'medium',
        })
        expect(resolveClaudeThinkingSpecFallback('anthropic.claude-sonnet-4.6')).toMatchObject({
            mode: 'adaptive',
            canDisable: true,
            levels: ['low', 'medium', 'high', 'max'],
        })
        expect(resolveClaudeThinkingSpecFallback('claude-opus-4-6-20260205')).toMatchObject({
            mode: 'adaptive',
            canDisable: true,
            levels: ['low', 'medium', 'high', 'max'],
        })
        expect(resolveClaudeThinkingSpecFallback('claude-opus-4-60')).toMatchObject({
            mode: 'budget',
            canDisable: true,
            levels: ['low', 'medium', 'high'],
        })
        expect(resolveClaudeThinkingSpecFallback('claude-haiku-4-5-20251001')).toMatchObject({
            mode: 'budget',
            canDisable: true,
            levels: ['low', 'medium', 'high'],
        })
        expect(resolveClaudeThinkingSpecFallback('my-claude-deployment')).toMatchObject({
            mode: 'budget',
            canDisable: true,
            levels: ['low', 'medium', 'high'],
        })
        expect(resolveClaudeThinkingSpecFallback('claude-3-5-sonnet-20241022').supported).toBe(false)
        expect(resolveClaudeThinkingSpecFallback('claude-3-5-haiku-20241022').supported).toBe(false)
        expect(resolveClaudeThinkingSpecFallback('claude-3-haiku-20240307').supported).toBe(false)
    })

    it('prefers cached capabilities in resolveModelThinkingSpec', () => {
        const cached = parseAnthropicModelCapabilities({
            id: 'claude-3-5-sonnet-20241022',
            capabilities: {
                thinking: {
                    supported: true,
                    types: { adaptive: { supported: true }, disabled: { supported: true } },
                },
                effort: {
                    supported: true,
                    low: { supported: true },
                    high: { supported: true },
                },
            },
        })
        expect(resolveModelThinkingSpec('Claude', 'claude-3-5-sonnet-20241022', cached)).toMatchObject({
            supported: true,
            mode: 'adaptive',
            levels: ['low', 'high'],
        })
    })

    it('resolves per-action thinking overrides cleanly', () => {
        expect(resolveActionThinking({ thinking: false, thinkingLevel: 'high' }, 'Claude')).toEqual({
            thinkingEnabled: false,
            thinkingLevel: 'high',
        })
        expect(resolveActionThinking({ thinking: false, thinkingLevel: 'medium' }, 'Gemini')).toEqual({})
        expect(resolveActionThinking({ thinking: false }, 'Gemini')).toEqual({
            thinkingEnabled: false,
            thinkingLevel: undefined,
        })
        expect(resolveActionThinking({ thinking: true, thinkingLevel: 'xhigh' }, 'Gemini')).toEqual({
            thinkingEnabled: true,
            thinkingLevel: 'xhigh',
        })
        expect(resolveActionThinking({ thinking: false, thinkingLevel: 'medium' }, 'OpenAI')).toEqual({})
        expect(resolveActionThinking({ thinking: false }, 'OpenAI')).toEqual({
            thinkingEnabled: false,
            thinkingLevel: undefined,
        })
    })
})

describe('Gemini filtering & capability parsing', () => {
    it('filters out non-chat models and models without generateContent', () => {
        expect(
            isGeminiChatModel({ name: 'models/gemini-4-neon', supportedGenerationMethods: ['generateContent'] })
        ).toBe(true)
        expect(
            isGeminiChatModel({ name: 'models/gemma-4-31b-it', supportedGenerationMethods: ['generateContent'] })
        ).toBe(true)
        expect(
            isGeminiChatModel({ name: 'models/gemini-2.5-flash-lite', supportedGenerationMethods: ['generateContent'] })
        ).toBe(true)
        expect(isGeminiChatModel({ name: 'models/gemini-custom' })).toBe(true)

        expect(isGeminiChatModel({ name: 'models/gemini-4-neon', supportedGenerationMethods: ['embedContent'] })).toBe(
            false
        )
        for (const nonChat of [
            'models/nano-banana-pro-preview',
            'models/imagen-4.0-generate-001',
            'models/gemini-2.5-flash-image',
            'models/gemini-3.1-flash-lite-image',
            'models/gemini-2.0-flash-preview-image-generation',
            'models/gemini-2.5-flash-preview-tts',
            'models/gemini-3.8-flash-tts',
            'models/gemini-2.0-flash-live-001',
            'models/veo-3.0-generate-preview',
            'models/lyria-realtime-exp',
            'models/gemini-2.5-flash-native-audio-preview',
            'models/text-embedding-004',
            'models/aqa',
            'models/gemini-robotics-er-2-preview',
            'models/gemini-2.5-computer-use-preview',
            'models/deep-research-preview-04-2026',
            'models/gemini-omni-flash-preview',
            'models/genie-4',
            'models/gemini-3.5-transcribe',
            'models/gemini-3.5-transcribe-live',
            'models/antigravity-preview-09-2026',
            'models/gemini-decision-1',
            'models/gemini-3.1-pro-preview-customtools',
        ]) {
            expect(isGeminiChatModel({ name: nonChat, supportedGenerationMethods: ['generateContent'] })).toBe(false)
        }
    })

    it('excludes deprecated Gemini models by ID while keeping non-deprecated gemini-2.5-flash-lite and active aliases', () => {
        for (const deprecated of [
            'models/gemini-1.0-pro',
            'models/gemini-1.5-pro',
            'models/gemini-1.5-flash-8b',
            'models/gemini-2.0-flash',
            'models/gemini-2.0-flash-lite',
            'models/gemini-2.5-flash',
            'models/gemini-2.5-flash-lite-preview-06-17',
            'models/gemini-2.5-flash-lite-preview-09-2025',
            'models/gemini-2.5-flash-preview-05-20',
            'models/gemini-2.5-pro',
            'models/gemini-2.5-pro-preview-06-05',
            'models/gemini-3-pro-preview',
            'models/gemini-3.1-flash-lite-preview',
            'models/gemini-3.5-flash',
            'models/gemini-3.7-flash',
            'models/gemini-4-argon',
            'models/gemini-exp-1206',
            'models/gemma-2-27b-it',
            'models/gemini-pro',
            'models/gemini-pro-001',
            'models/gemini-pro-vision',
            'models/gemini-ultra',
        ]) {
            expect(isGeminiDeprecatedModel({ name: deprecated })).toBe(true)
        }

        for (const active of [
            'models/gemini-2.5-flash-lite',
            'models/gemini-3-flash-preview',
            'models/gemini-3.1-pro-preview',
            'models/gemini-3.1-flash-lite',
            'models/gemini-3.5-flash-lite',
            'models/gemini-3.6-flash',
            'models/gemini-3.8-flash',
            'models/gemini-4-neon',
            'models/gemini-4-hydrogen',
            'models/gemini-4-carbon',
            'models/gemini-flash-latest',
            'models/gemini-pro-latest',
            'models/gemini-flash-lite-latest',
            'models/gemma-3-27b-it',
            'models/gemma-4-31b-it',
        ]) {
            expect(isGeminiDeprecatedModel({ name: active })).toBe(false)
        }
    })

    it('resolves the complete Gemini/Gemma thinking spec matrix', () => {
        expect(resolveGeminiThinkingSpecFallback('models/gemini-4-neon')).toMatchObject({
            supported: true,
            mode: 'level',
            canDisable: false,
            offLevel: 'low',
            levels: ['low', 'medium', 'high', 'xhigh'],
            defaultLevel: 'high',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-4-hydrogen-preview')).toMatchObject({
            levels: ['low', 'medium', 'high', 'xhigh'],
            defaultLevel: 'high',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-4-carbon')).toMatchObject({
            supported: true,
            mode: 'level',
            canDisable: false,
            offLevel: 'low',
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'medium',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-3.8-flash')).toMatchObject({
            offLevel: 'low',
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'medium',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-3.1-pro-preview')).toMatchObject({
            offLevel: 'low',
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'high',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-3.1-pro-preview-customtools')).toMatchObject({
            offLevel: 'low',
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'high',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-3-pro-preview')).toMatchObject({
            offLevel: 'low',
            levels: ['low', 'high'],
            defaultLevel: 'high',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-3.6-flash')).toMatchObject({
            offLevel: 'minimal',
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'medium',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-3.5-flash')).toMatchObject({
            offLevel: 'minimal',
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'medium',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-3.5-flash-lite')).toMatchObject({
            offLevel: 'minimal',
            defaultLevel: 'medium',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-3-flash-preview')).toMatchObject({
            offLevel: 'minimal',
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'high',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-robotics-er-2-preview')).toMatchObject({
            offLevel: 'minimal',
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'high',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-flash-lite-latest')).toMatchObject({
            offLevel: 'minimal',
            defaultLevel: 'medium',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-flash-latest')).toMatchObject({
            offLevel: 'low',
            defaultLevel: 'medium',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-pro-latest')).toMatchObject({
            offLevel: 'low',
            defaultLevel: 'medium',
        })
        expect(resolveGeminiThinkingSpecFallback('gemma-4-26b-a4b-it')).toMatchObject({
            supported: true,
            mode: 'level',
            canDisable: false,
            offLevel: 'minimal',
            levels: ['high'],
            defaultLevel: 'high',
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-2.5-flash-lite')).toMatchObject({
            supported: true,
            mode: 'budget',
            canDisable: true,
            offLevel: 'off',
            offBudget: 0,
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'medium',
            budgetMap: { low: 1024, medium: 8192, high: 24576 },
        })
        expect(resolveGeminiThinkingSpecFallback('gemini-2.5-pro')).toMatchObject({
            supported: true,
            mode: 'budget',
            canDisable: false,
            offLevel: 'low',
            offBudget: 128,
            levels: ['low', 'medium', 'high'],
            defaultLevel: 'medium',
        })
        for (const nonThinking of [
            '',
            'gemma-3-27b-it',
            'gemini-2.0-flash',
            'gemini-1.5-pro',
            'gemini-pro',
            'gemini-3.8-flash-tts',
            'gemini-omni-flash-preview',
            'deep-research-preview-04-2026',
            'nano-banana-pro-preview',
            'genie-4',
            'gemini-3.5-transcribe',
            'gemini-3.5-transcribe-live',
            'antigravity-preview-09-2026',
            'gemini-decision-1',
            'unknown-custom-model',
        ]) {
            expect(resolveGeminiThinkingSpecFallback(nonThinking).supported).toBe(false)
        }
    })

    it('parses native Gemini capabilities and respects apiReportsThinking vs proxy fallback', () => {
        const officialThinking = parseGeminiModelCapabilities(
            {
                name: 'models/gemini-4-neon',
                supportedGenerationMethods: ['generateContent'],
                thinking: true,
            },
            { apiReportsThinking: true }
        )
        expect(officialThinking).toEqual({
            thinking: {
                supported: true,
                mode: 'level',
                canDisable: false,
                offLevel: 'low',
                levels: ['low', 'medium', 'high', 'xhigh'],
                defaultLevel: 'high',
            },
        })

        // Official API omits `thinking` on non-thinking models when batch reports thinking booleans.
        const officialNonThinking = parseGeminiModelCapabilities(
            {
                name: 'models/gemini-4-no-think',
                supportedGenerationMethods: ['generateContent'],
            },
            { apiReportsThinking: true }
        )
        expect(officialNonThinking.thinking?.supported).toBe(false)

        // Proxy omitting `thinking` on all models falls back to name heuristics.
        const proxyModel = parseGeminiModelCapabilities(
            {
                name: 'models/gemini-4-neon',
                supportedGenerationMethods: ['generateContent'],
            },
            { apiReportsThinking: false }
        )
        expect(proxyModel.thinking?.supported).toBe(true)
        expect(proxyModel.thinking?.levels).toEqual(['low', 'medium', 'high', 'xhigh'])

        // Cached capability always takes priority in resolveModelThinkingSpec.
        expect(resolveModelThinkingSpec('Gemini', 'gemini-4-neon', officialNonThinking).supported).toBe(false)
        expect(resolveModelThinkingSpec('Gemini', 'gemini-4-neon').levels).toEqual(['low', 'medium', 'high', 'xhigh'])
    })

    it('builds distinct translation cache keys across thinking toggles, tiers, and overrides', () => {
        expect(
            buildTranslationThinkingCacheKey(undefined, 'Gemini', 'gemini-4-neon', {
                thinkingEnabled: false,
                geminiThinkingLevel: 'xhigh',
            })
        ).toBe('thinking=0:')
        expect(
            buildTranslationThinkingCacheKey(undefined, 'Gemini', 'gemini-4-neon', {
                thinkingEnabled: true,
                geminiThinkingLevel: 'medium',
            })
        ).toBe('thinking=1:medium')
        expect(
            buildTranslationThinkingCacheKey(undefined, 'Gemini', 'gemini-4-neon', {
                thinkingEnabled: true,
                geminiThinkingLevel: 'xhigh',
            })
        ).toBe('thinking=1:xhigh')
        // Legacy `{ thinking: false, thinkingLevel: 'medium' }` is ignored for Gemini
        expect(
            buildTranslationThinkingCacheKey({ thinking: false, thinkingLevel: 'medium' }, 'Gemini', 'gemini-4-neon', {
                thinkingEnabled: true,
                geminiThinkingLevel: 'xhigh',
            })
        ).toBe('thinking=1:xhigh')
        // Explicit per-action OFF override on Gemini
        expect(
            buildTranslationThinkingCacheKey({ thinking: false }, 'Gemini', 'gemini-4-neon', {
                thinkingEnabled: true,
                geminiThinkingLevel: 'xhigh',
            })
        ).toBe('thinking=0:')

        expect(
            buildTranslationThinkingCacheKey(undefined, 'Claude', 'claude-opus-5-5', {
                claudeThinking: true,
                claudeThinkingLevel: 'max',
            })
        ).toBe('thinking=1:max')
        expect(
            buildTranslationThinkingCacheKey({ thinking: false }, 'Claude', 'claude-opus-5-5', {
                claudeThinking: true,
                claudeThinkingLevel: 'max',
            })
        ).toBe('thinking=0:')

        expect(
            buildTranslationThinkingCacheKey(undefined, 'MiniMax', 'MiniMax-M4', {
                miniMaxM4ThinkingLevel: 'xhigh',
            })
        ).toBe('thinking=m4:xhigh')
        expect(
            buildTranslationThinkingCacheKey(undefined, 'MiniMax', 'MiniMax-M3', {
                thinkingEnabled: true,
                miniMaxM4ThinkingLevel: 'xhigh',
            })
        ).toBe('thinking=1')
        expect(
            buildTranslationThinkingCacheKey(undefined, 'OpenAI', 'gpt-5', {
                thinkingEnabled: false,
            })
        ).toBe('thinking=0')
    })

    it('guards normalizeModelId and resolveModelThinkingSpec against nullish model IDs', () => {
        expect(normalizeModelId(undefined)).toBe('')
        expect(normalizeModelId(null)).toBe('')
        expect(resolveModelThinkingSpec('Claude', undefined as unknown as string).mode).toBe('budget')
        expect(resolveModelThinkingSpec('Gemini', undefined as unknown as string).supported).toBe(false)
    })
})

describe('raw cached capability fact extraction & dynamic derivation', () => {
    it('round-trips Claude raw facts losslessly with parseAnthropicModelCapabilities', () => {
        const cases: IRawAnthropicModel[] = [
            {
                id: 'claude-opus-6-0',
                max_tokens: 128000,
                capabilities: {
                    thinking: {
                        supported: true,
                        types: { adaptive: { supported: true }, disabled: { supported: false } },
                    },
                    effort: {
                        supported: true,
                        ultra: { supported: true },
                        low: { supported: true },
                        high: { supported: true },
                        medium: { supported: false },
                    },
                },
            },
            {
                id: 'claude-custom-no-think',
                capabilities: {
                    thinking: { supported: false },
                },
            },
            {
                // Effort supported with no level entries must preserve effort.supported: true for adaptive detection.
                id: 'claude-effort-only',
                capabilities: {
                    thinking: { supported: true },
                    effort: { supported: true },
                },
            },
            {
                id: 'claude-opus-4-6',
                capabilities: {
                    thinking: {
                        supported: true,
                        types: { adaptive: { supported: true }, disabled: { supported: true } },
                    },
                    effort: {
                        supported: false,
                        ultra: { supported: true },
                    },
                },
            },
            {
                id: 'claude-max-output-only',
                max_output_tokens: 8192,
            },
        ]

        for (const raw of cases) {
            const facts = extractClaudeCachedFacts(raw)
            expect(facts).toBeDefined()
            const derived = deriveClaudeCapabilitiesFromFacts(raw.id, facts)
            const direct = parseAnthropicModelCapabilities(raw)
            expect(derived?.maxOutputTokens).toBe(direct.maxOutputTokens)
            expect(derived?.thinking).toEqual(direct.thinking)
        }

        expect(extractClaudeCachedFacts({ id: 'claude-no-facts' })).toBeUndefined()
        expect(deriveClaudeCapabilitiesFromFacts('claude-no-facts', {})).toBeUndefined()
        expect(deriveClaudeCapabilitiesFromFacts('claude-no-facts', undefined)).toBeUndefined()
    })

    it('extracts minimal Gemini { thinking } facts and derives capabilities dynamically', () => {
        expect(extractGeminiCachedFacts({ name: 'models/gemini-4-neon', thinking: true })).toEqual({ thinking: true })
        expect(extractGeminiCachedFacts({ name: 'models/gemini-4-no-think', thinking: false })).toEqual({
            thinking: false,
        })
        expect(extractGeminiCachedFacts({ name: 'models/gemini-4-omitted' }, { apiReportsThinking: true })).toEqual({
            thinking: false,
        })
        expect(
            extractGeminiCachedFacts({ name: 'models/gemini-4-proxy' }, { apiReportsThinking: false })
        ).toBeUndefined()

        expect(deriveGeminiCapabilitiesFromFacts('gemini-4-neon', { thinking: true })?.thinking).toEqual(
            parseGeminiModelCapabilities({ name: 'models/gemini-4-neon', thinking: true }).thinking
        )
        expect(deriveGeminiCapabilitiesFromFacts('gemini-4-neon', { thinking: false })?.thinking?.supported).toBe(false)
        expect(deriveGeminiCapabilitiesFromFacts('gemini-4-neon', {})).toBeUndefined()
        expect(deriveGeminiCapabilitiesFromFacts('gemini-4-neon', undefined)).toBeUndefined()
    })
})
