import { createElement, useMemo } from 'react'
import { ThemeProvider } from 'baseui-sd'
import { createLightTheme } from 'baseui-sd/themes'
import { toCssFontFamily } from '../font-family'
import { useSettings } from '../hooks/useSettings'
import { useTheme } from '../hooks/useTheme'

/** Gives the baseui components (buttons, selects, menus) the UI font family, which they don't inherit. */
export function UIFontProvider({ children }: { children: React.ReactNode }) {
    const { theme } = useTheme()
    const { settings } = useSettings()

    const fontTheme = useMemo(() => {
        const primaryFontFamily = toCssFontFamily(settings.uiFontFamily)
        // Only the typography is replaced, so this works for the light and the dark theme.
        return primaryFontFamily ? { ...theme, typography: createLightTheme({ primaryFontFamily }).typography } : theme
    }, [theme, settings.uiFontFamily])

    // Not JSX: the props type of baseui's ThemeProvider leaves out children.
    return createElement(ThemeProvider, { theme: fontTheme }, children)
}
