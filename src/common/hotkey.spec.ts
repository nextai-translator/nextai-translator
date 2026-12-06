import { describe, expect, it } from 'vitest'
import { normalizeHotkey } from './utils'

describe('normalizeHotkey', () => {
    it('keeps the minus key in a plus-separated hotkey', () => {
        expect(normalizeHotkey('ctrl+-')).toBe('ctrl+-')
        expect(normalizeHotkey('CommandOrControl+Shift+-')).toBe('CommandOrControl+Shift+-')
    })

    it('still converts the legacy dash separator', () => {
        expect(normalizeHotkey('ctrl-shift-y')).toBe('ctrl+shift+y')
    })

    it('trims and tolerates empty values', () => {
        expect(normalizeHotkey(' alt+y ')).toBe('alt+y')
        expect(normalizeHotkey(undefined)).toBe('')
    })
})
