import { describe, expect, it } from 'vitest'
import { filterModelOptions, isDatedModel, sortModelOptions } from './model-option-filter'

interface Option {
    id: string
    name: string
}

// Shaped like an OpenRouter listing: the models a user searches for sit far
// down a list of several hundred.
const options: Option[] = [
    ...Array.from({ length: 40 }, (_, i) => ({ id: `vendor/model-${i}`, name: `Model ${i}` })),
    { id: 'bytedance-seed/seed-2-1-turbo', name: 'Seed 2.1 Turbo' },
    { id: 'bytedance-seed/seed-2.0-code', name: 'Seed 2.0 Code' },
    { id: 'bytedance-seed/seed-2.0-lite', name: 'Seed 2.0 Lite' },
]

describe('filterModelOptions', () => {
    it('returns everything for an empty query', () => {
        expect(filterModelOptions(options, '')).toHaveLength(options.length)
        expect(filterModelOptions(options, '   ')).toHaveLength(options.length)
    })

    it('matches on both id and display name, case insensitively', () => {
        expect(filterModelOptions(options, 'seed').map((o) => o.id)).toEqual([
            'bytedance-seed/seed-2-1-turbo',
            'bytedance-seed/seed-2.0-code',
            'bytedance-seed/seed-2.0-lite',
        ])
        expect(filterModelOptions(options, 'SEED 2.0 Lite').map((o) => o.id)).toEqual(['bytedance-seed/seed-2.0-lite'])
    })

    it('returns no matches for an unknown model', () => {
        expect(filterModelOptions(options, 'no-such-model')).toEqual([])
    })
})

describe('sortModelOptions', () => {
    it('sorts generations numerically and leaves models in the same generation in provider order', () => {
        const ids = [
            'gpt-5.6-luna',
            'gpt-6.2-sol',
            'other-latest',
            'gpt-audio-mini-2025-12-15',
            'gpt-6.10',
            'gpt-6-luna',
            'gpt-6.2-astra',
            'gpt-6.1-terra-2026-10-01',
            'gpt-4o',
            'llama-3.3-70b',
        ]
        const models = ids.map((id) => ({ id, name: id }))
        expect(sortModelOptions(models).map(({ id }) => id)).toEqual([
            'gpt-6.10',
            'gpt-6.2-sol',
            'gpt-6.2-astra',
            'gpt-6.1-terra-2026-10-01',
            'gpt-6-luna',
            'gpt-5.6-luna',
            'gpt-4o',
            'llama-3.3-70b',
            'other-latest',
            'gpt-audio-mini-2025-12-15',
        ])
        expect(models.map(({ id }) => id)).toEqual(ids)
    })
})

describe('isDatedModel', () => {
    it.each([
        'gpt-5.5-2026-04-23',
        'anthropic/claude-sonnet-4-20250514',
        'google/gemini-2.5-flash-preview-09-2025:free',
        'gemini-2.5-pro-preview-05-06',
        'gpt-4-0613',
    ])('recognizes release dates in %s', (id) => {
        expect(isDatedModel({ id, name: id })).toBe(true)
    })

    it.each(['gpt-6.2-sol', 'claude-sonnet-4-5', 'gpt-4-32k', 'qwen2.5-72b'])('retains undated model %s', (id) => {
        expect(isDatedModel({ id, name: id })).toBe(false)
    })
})
