import { describe, expect, it } from 'vitest'
import { getLangConfig, intoLangCode } from './index'

describe('getLangConfig', () => {
    it('builds a fallback command prompt for an unknown language code', () => {
        const config = getLangConfig('foo' as never)
        expect(config.name).toBe('Unknown')
        expect(config.genCommandPrompt(getLangConfig('en'))).toContain('foo')
    })
})

describe('intoLangCode', () => {
    it('falls back to en for names inherited from Object.prototype', () => {
        expect(intoLangCode('toString')).toBe('en')
        expect(intoLangCode('constructor')).toBe('en')
        expect(intoLangCode('__proto__')).toBe('en')
    })

    it('keeps known language codes', () => {
        expect(intoLangCode('ja')).toBe('ja')
    })
})
