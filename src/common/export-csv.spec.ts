import { afterEach, describe, expect, it, vi } from 'vitest'
import { exportToCsv } from './utils'

async function exportedHref(rows: Record<string, string | number>[]) {
    let href = ''
    const setAttribute = HTMLAnchorElement.prototype.setAttribute
    vi.spyOn(HTMLAnchorElement.prototype, 'setAttribute').mockImplementation(function (
        this: HTMLAnchorElement,
        name: string,
        value: string
    ) {
        if (name === 'href') href = value
        setAttribute.call(this, name, value)
    })
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined)
    await exportToCsv('foo', rows)
    return decodeURIComponent(href.slice('data:text/csv;charset=utf-8,'.length))
}

describe('exportToCsv', () => {
    afterEach(() => {
        vi.restoreAllMocks()
    })

    it('starts the file with a byte order mark, not the text "ufeff"', async () => {
        const csv = await exportedHref([{ text: 'foo', answer: 'bar' }])
        expect(csv.startsWith('﻿')).toBe(true)
        expect(csv).not.toContain('ufeff')
    })

    it('doubles double quotes inside a field', async () => {
        const csv = await exportedHref([{ text: 'say "foo"', answer: 'bar' }])
        expect(csv).toContain('"say ""foo""","bar",')
    })
})
