import { describe, expect, it } from 'vitest'
import { syncElementLanguage } from './document-language'

describe('syncElementLanguage', () => {
    it('sets lang and rtl direction for Arabic', () => {
        const element = document.createElement('div')
        syncElementLanguage(element, 'ar')
        expect(element.lang).toBe('ar')
        expect(element.dir).toBe('rtl')
    })

    it('keeps left-to-right direction for other languages', () => {
        const element = document.createElement('div')
        syncElementLanguage(element, 'en')
        expect(element.lang).toBe('en')
        expect(element.dir).toBe('ltr')
    })
})
