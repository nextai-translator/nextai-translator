/* eslint-disable camelcase */
import { describe, expect, it } from 'vitest'
import { isThinkingLevel } from './interfaces'
import {
    clampThinkingLevel,
    formatThinkingLevelLabel,
    isClaudeRetiredModel,
    normalizeModelId,
    parseAnthropicModelCapabilities,
    resolveActionThinking,
    resolveClaudeThinkingSpecFallback,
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
            max_input_tokens: 200000,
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

        expect(caps.maxInputTokens).toBe(200000)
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
        expect(resolveActionThinking({ thinking: false, thinkingLevel: 'medium' }, 'OpenAI')).toEqual({})
        expect(resolveActionThinking({ thinking: false }, 'OpenAI')).toEqual({
            thinkingEnabled: false,
            thinkingLevel: undefined,
        })
    })
})
