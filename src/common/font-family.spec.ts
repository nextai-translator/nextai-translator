import { describe, expect, it } from 'vitest'
import { toCssFontFamily } from './font-family'

describe('toCssFontFamily', () => {
    it('keeps the default font when nothing is set', () => {
        expect(toCssFontFamily(undefined)).toBeUndefined()
        expect(toCssFontFamily('')).toBeUndefined()
        expect(toCssFontFamily(' , ')).toBeUndefined()
    })

    it('quotes font names, keeps generic keywords and adds a fallback', () => {
        expect(toCssFontFamily('Source Sans 3, serif')).toBe('"Source Sans 3", serif, system-ui, sans-serif')
        expect(toCssFontFamily('"Microsoft YaHei",')).toBe('"Microsoft YaHei", system-ui, sans-serif')
    })

    it('drops characters that could end the declaration', () => {
        expect(toCssFontFamily('Arial; } body { color: red')).toBe('"Arial  body  color: red", system-ui, sans-serif')
    })
})
