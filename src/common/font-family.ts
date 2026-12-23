// CSS keywords, which stop working when quoted.
const genericFamilies = new Set(['serif', 'sans-serif', 'monospace', 'cursive', 'fantasy', 'system-ui'])

/**
 * Turns the font names typed by the user (comma separated) into a `font-family` value
 * with a fallback. Returns undefined when there is none, to keep the default font.
 */
export function toCssFontFamily(value: string | null | undefined): string | undefined {
    const names = (value ?? '')
        .split(',')
        .map((name) => name.replace(/["'\\;{}<>\r\n]/g, '').trim())
        .filter(Boolean)
        // Quotes keep names such as "Source Sans 3" valid.
        .map((name) => (genericFamilies.has(name.toLowerCase()) || name.startsWith('-') ? name : `"${name}"`))
    return names.length > 0 ? [...names, 'system-ui', 'sans-serif'].join(', ') : undefined
}
