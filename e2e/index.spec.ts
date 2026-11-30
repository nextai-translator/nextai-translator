import path from 'node:path'
import { expect, test } from './fixtures'
import { getOptionsPageUrl, getPopupPageUrl, selectExampleText } from './common'
import {
    containerID,
    popupThumbID,
    popupCardID,
    popupCardInnerContainerId,
} from '../src/browser-extension/content_script/consts'

test('popup card should be visible', async ({ page }) => {
    await page.goto(`file:${path.join(__dirname, 'test.html')}`)
    await selectExampleText(page)

    const container = page.locator(`#${containerID}`)
    const thumb = container.locator(`#${popupThumbID}`)
    await expect(thumb).toBeVisible()
    await thumb.click()
    const popupCard = container.locator(`#${popupCardID}`)
    await expect(popupCard).toBeAttached()
    await expect(page.locator(`#${popupCardInnerContainerId}`)).toBeVisible()
})

test('popup page should be opened', async ({ page, extensionId }) => {
    await page.goto(getPopupPageUrl(extensionId))
    await expect(page.getByTestId('popup-container')).toBeVisible()
})

test('switches to Sync directly in the toolbar popup', async ({ context, page, extensionId }) => {
    const popupURL = getPopupPageUrl(extensionId)
    const url = 'https://api.openai.com/popup-settings.json'
    await page.route(url, (route) => route.fulfill({ status: route.request().method() === 'PUT' ? 201 : 404 }))
    await page.goto(popupURL)
    const pageCount = context.pages().length

    const sync = page.getByRole('tab', { name: 'Sync', exact: true })
    await sync.click()
    await expect(sync).toHaveAttribute('aria-selected', 'true')
    await expect(page).toHaveURL(popupURL)
    expect(context.pages()).toHaveLength(pageCount)

    await page.locator('#webdav-url').fill(url)
    await page.locator('#webdav-passphrase').fill('browser test passphrase')
    await page.getByRole('button', { name: 'Sync now' }).click()
    await expect(page.getByRole('status')).toHaveText('Settings synced.')
    await page.getByRole('tab', { name: 'General', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Appearance' })).toBeVisible()
})

test('options page should be opened', async ({ page, extensionId }) => {
    await page.goto(getOptionsPageUrl(extensionId))
    await expect(page.getByTestId('settings-container')).toBeVisible()
})

test('Chinese settings tabs stay on one line and shortcut recorders fit their rows', async ({ page, extensionId }) => {
    await page.addInitScript(() => {
        Object.defineProperty(navigator, 'languages', { get: () => ['zh-Hans'] })
    })
    await page.goto(getOptionsPageUrl(extensionId))
    await expect(page.getByTestId('settings-container')).toBeVisible()
    await page.evaluate(() => new Promise<void>((resolve) => chrome.storage.sync.set({ i18n: 'zh-Hans' }, resolve)))
    await page.reload()

    const shortcuts = page.getByRole('tab', { name: '快捷键' })
    const sync = page.getByRole('tab', { name: '同步' })
    const tablist = page.getByRole('tablist')
    await page.setViewportSize({ width: 584, height: 780 })
    await expect(shortcuts).toBeVisible()
    expect((await shortcuts.boundingBox())!.width).toBeGreaterThan((await sync.boundingBox())!.width)

    for (const width of [584, 440]) {
        await page.setViewportSize({ width, height: 780 })
        const tabs = await tablist.getByRole('tab').evaluateAll((elements) =>
            elements.map((tab) => {
                const range = document.createRange()
                range.selectNodeContents(tab)
                const text = [...tab.childNodes].find((child) => child.nodeType === Node.TEXT_NODE)
                if (text) range.selectNodeContents(text)
                const textLines = [...range.getClientRects()].filter((rect) => rect.height > 0).length
                return { textLines, whiteSpace: getComputedStyle(tab).whiteSpace }
            })
        )
        expect(tabs).toHaveLength(5)
        expect(tabs.every(({ textLines, whiteSpace }) => textLines === 1 && whiteSpace === 'nowrap')).toBe(true)
        await shortcuts.click()
        for (const id of ['hotkey-recorder', 'display-window-hotkey-recorder']) {
            const recorder = page.getByTestId(id)
            await expect(recorder).toBeVisible()
            expect(
                await recorder.evaluate((input) => {
                    const bounds = input.getBoundingClientRect()
                    const control = input.closest('[role="group"]')!.getBoundingClientRect()
                    return bounds.left >= control.left - 1 && bounds.right <= control.right + 1
                })
            ).toBe(true)
        }
    }
})

test('short settings choices work as keyboard-accessible segments and persist', async ({ page, extensionId }) => {
    await page.setViewportSize({ width: 440, height: 850 })
    await page.goto(getOptionsPageUrl(extensionId))
    await expect(page.getByTestId('settings-container')).toBeVisible()
    await page.evaluate(
        () =>
            new Promise<void>((resolve) =>
                chrome.storage.sync.set({ apiKeys: 'test-only', noModelsAPISupport: true }, resolve)
            )
    )
    await page.reload()

    const theme = page.getByRole('radiogroup', { name: 'Theme', exact: true })
    const system = theme.getByRole('radio', { name: 'Follow the System' })
    await expect(system).toBeChecked()
    await system.focus()
    await page.keyboard.press('ArrowRight')
    await expect(theme.getByRole('radio', { name: 'Dark' })).toBeChecked()

    const detection = page.getByRole('radiogroup', { name: 'Language detection engine' })
    await detection.getByText('Bing', { exact: true }).click()
    await expect(detection.getByRole('radio', { name: 'Bing' })).toBeChecked()
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    await expect
        .poll(() =>
            page.evaluate(
                () =>
                    new Promise((resolve) => {
                        chrome.storage.sync.get(['themeType', 'languageDetectionEngine'], resolve)
                    })
            )
        )
        .toEqual({ themeType: 'dark', languageDetectionEngine: 'bing' })

    await page.reload()
    await expect(theme.getByRole('radio', { name: 'Dark' })).toBeChecked()
    await expect(detection.getByRole('radio', { name: 'Bing' })).toBeChecked()

    await page.setViewportSize({ width: 584, height: 850 })
    const appearance = page.getByRole('group', { name: 'Appearance', exact: true })
    const controlScale = await appearance.evaluate((group) => {
        const metrics = (control: Element, label: Element) => ({
            height: control.getBoundingClientRect().height,
            fontSize: getComputedStyle(label).fontSize,
        })
        const select = group.querySelector('[data-baseweb="select"] > div')!
        const input = group.querySelector('[data-baseweb="input"]')!
        const segments = group.querySelector('[role="radiogroup"]')!
        return {
            select: metrics(select, select.querySelector('input')!),
            input: metrics(input, input.querySelector('input')!),
            segments: metrics(segments, segments.querySelector('span')!),
        }
    })
    expect(controlScale.select).toEqual(controlScale.segments)
    expect(controlScale.input).toEqual(controlScale.segments)
    expect(controlScale.segments.height).toBe(30)

    const modelInput = page.getByRole('textbox', { name: 'API Model', exact: true })
    const model = await modelInput.evaluate((input) => {
        const box = input.closest('[data-baseweb="input"]')!
        const dropdown = document.querySelector('[data-baseweb="select"] > div')!
        const metrics = (control: Element) => {
            const bounds = control.getBoundingClientRect()
            const arrow = control.querySelector('svg')!
            const iconBounds = arrow.getBoundingClientRect()
            return {
                height: bounds.height,
                radius: getComputedStyle(control).borderTopLeftRadius,
                fill: getComputedStyle(control).backgroundColor,
                arrow: arrow.querySelector('path')?.getAttribute('d'),
                arrowInset: Math.round(bounds.right - iconBounds.right),
                arrowCenterOffset: Math.round(
                    iconBounds.top + iconBounds.height / 2 - (bounds.top + bounds.height / 2)
                ),
            }
        }
        return { model: metrics(box), dropdown: metrics(dropdown), fontSize: getComputedStyle(input).fontSize }
    })
    expect(model.model).toEqual(model.dropdown)
    expect(model.fontSize).toBe(controlScale.select.fontSize)
    await modelInput.click()
    const options = page.getByRole('listbox', { name: 'API Model' })
    const miniModel = options.getByRole('option', { name: 'gpt-4.1-mini', exact: true })
    await expect(miniModel).toBeVisible()
    await miniModel.click()
    await expect(modelInput).toHaveValue('gpt-4.1-mini')

    const checkmark = page
        .getByRole('group', { name: 'Auto Translate', exact: true })
        .locator('[data-baseweb="checkbox"] > span')
        .first()
    await expect(checkmark).toHaveCSS('border-top-left-radius', '5px')

    for (const segments of [theme, detection]) {
        const geometry = await segments.evaluate((group) => {
            const bounds = group.getBoundingClientRect()
            const column = group.parentElement!.getBoundingClientRect()
            return { rightGap: Math.abs(column.right - bounds.right), height: bounds.height }
        })
        expect(geometry.rightGap).toBeLessThan(1)
        expect(geometry.height).toBeLessThanOrEqual(36)
    }

    await page.setViewportSize({ width: 440, height: 850 })
    await page.getByRole('tab', { name: 'TTS', exact: true }).click()
    const voiceProvider = page.getByRole('radiogroup', { name: 'Provider' })
    await expect(voiceProvider.getByRole('radio')).toHaveCount(2)
    await expect(voiceProvider.getByRole('radio', { name: 'System Default' })).toBeVisible()
    expect(await voiceProvider.evaluate((group) => group.scrollWidth <= group.clientWidth)).toBe(true)
})
