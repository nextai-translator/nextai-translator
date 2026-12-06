import i18next from 'i18next'
import { getLangConfig, LangCode } from './lang'

// The shared i18next instance that src/common/i18n.js configures. Its typings in this repo do not
// expose these members, so it is cast to the subset used here.
interface SharedI18n {
    language?: string
    on(event: 'languageChanged', listener: (lng: string) => void): void
    off(event: 'languageChanged', listener: (lng: string) => void): void
}
const sharedI18n = i18next as unknown as SharedI18n

/**
 * Sets `lang` and `dir` on an element from the UI language, so `:lang()` font rules and
 * right-to-left layout apply to it.
 */
export function syncElementLanguage(element: HTMLElement, lng: string | undefined = sharedI18n.language) {
    if (!lng) return
    element.lang = lng
    element.dir = getLangConfig(lng as LangCode).direction
}

/**
 * Keeps an element's `lang` and `dir` in step with the UI language, including after a language
 * change without a reload. Returns a function that stops the tracking.
 */
export function trackElementLanguage(element: HTMLElement): () => void {
    syncElementLanguage(element)
    const listener = (lng: string) => syncElementLanguage(element, lng)
    sharedI18n.on('languageChanged', listener)
    return () => sharedI18n.off('languageChanged', listener)
}

/**
 * Tracks <html lang> and <html dir>. Only call this from pages that own their document (extension
 * pages, the desktop window). The content script runs inside other sites, so it must not use this.
 */
export function trackDocumentLanguage() {
    trackElementLanguage(document.documentElement)
}
