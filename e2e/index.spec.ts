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

test('clears a saved API key when the input loses focus', async ({ page, extensionId }) => {
    await page.goto(getOptionsPageUrl(extensionId))
    await page.evaluate(
        () =>
            new Promise<void>((resolve) =>
                chrome.storage.sync.set({ apiKeys: 'test-only', noModelsAPISupport: true }, resolve)
            )
    )
    await page.reload()
    await expect(page.getByTestId('settings-container')).toBeVisible()

    const apiKey = page.locator('input[type="password"]:visible')
    await expect(apiKey).toHaveValue('test-only')
    await apiKey.fill('')
    await apiKey.blur()
    await expect
        .poll(() =>
            page.evaluate(
                () =>
                    new Promise((resolve) => {
                        chrome.storage.sync.get('apiKeys', ({ apiKeys }) => resolve(apiKeys))
                    })
            )
        )
        .toBe('')
    await page.reload()
    await expect(apiKey).toHaveValue('')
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
        // The resize re-renders the tab bar, so wait for it to settle instead of
        // measuring the tabs mid-render, when they briefly have no layout.
        await expect
            .poll(() =>
                tablist.getByRole('tab').evaluateAll((elements) =>
                    elements.map((tab) => {
                        const range = document.createRange()
                        range.selectNodeContents(tab)
                        const text = [...tab.childNodes].find((child) => child.nodeType === Node.TEXT_NODE)
                        if (text) range.selectNodeContents(text)
                        const textLines = [...range.getClientRects()].filter((rect) => rect.height > 0).length
                        return `${textLines}:${getComputedStyle(tab).whiteSpace}`
                    })
                )
            )
            .toEqual(Array(5).fill('1:nowrap'))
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

    const modelInput = page.getByRole('textbox', { name: 'Search or enter a model ID', exact: true })
    const modelOptions = page.getByRole('radiogroup', { name: 'API Model', exact: true })
    const models = modelOptions.getByRole('radio')
    await expect(modelOptions.getByText('gpt-6.2-sol', { exact: true })).toBeVisible()
    await expect(modelOptions.locator('label').first()).toHaveText('gpt-6.2-sol')
    await expect(modelOptions.getByRole('radio', { name: 'gpt-6-luna (recommended)' })).toBeChecked()
    const modelListMode = page.getByRole('radiogroup', { name: 'Model list', exact: true })
    await expect(modelListMode.getByRole('radio', { name: 'Basic' })).toBeChecked()
    const refreshModels = page.getByRole('button', { name: 'Refresh models', exact: true })
    const modelLabelId = await modelOptions.getAttribute('aria-labelledby')
    const modelLabel = page.locator(`[id="${modelLabelId}"]`)
    const selectedModelName = modelLabel.locator('xpath=following-sibling::span')
    await expect(selectedModelName).toHaveText('gpt-6-luna (recommended)')
    for (const width of [390, 440, 820]) {
        await page.setViewportSize({ width, height: 850 })
        const label = (await modelLabel.boundingBox())!
        const selection = (await selectedModelName.boundingBox())!
        const filter = (await modelListMode.boundingBox())!
        const search = (await modelInput.boundingBox())!
        const refresh = (await refreshModels.boundingBox())!
        const chips = (await modelOptions.boundingBox())!
        expect(label.x + label.width).toBeLessThan(selection.x)
        expect(Math.abs(selection.x + selection.width - refresh.x - refresh.width)).toBeLessThan(1)
        expect(label.y + label.height).toBeLessThan(search.y)
        if (width === 390) {
            expect(filter.y + filter.height).toBeLessThan(search.y)
            expect(search.width).toBeGreaterThan(200)
        } else {
            expect(filter.x + filter.width).toBeLessThan(search.x)
            expect(Math.abs(filter.y + filter.height / 2 - search.y - search.height / 2)).toBeLessThan(1)
        }
        expect(search.x + search.width).toBeLessThan(refresh.x)
        expect(Math.abs(search.y + search.height / 2 - refresh.y - refresh.height / 2)).toBeLessThan(1)
        expect(chips.y).toBeGreaterThan(refresh.y + refresh.height)
        expect(chips.x + chips.width).toBeLessThanOrEqual(width)
    }
    await expect(modelOptions.locator('label:has(input:checked) svg')).toHaveCount(0)
    await modelOptions.evaluate((list) => {
        list.style.maxHeight = '52px'
        list.scrollTop = list.scrollHeight
    })
    await modelOptions.hover()
    // The settings scroll inside their own box on the options page, so read the box the list sits in.
    const pageScrollTop = () =>
        modelOptions.evaluate((list) => {
            let box = list.parentElement
            while (box && getComputedStyle(box).overflowY !== 'auto') box = box.parentElement
            return box ? box.scrollTop : window.scrollY
        })
    const pageScroll = await pageScrollTop()
    await page.mouse.wheel(0, 400)
    // At the end of the list the wheel goes on to scroll the page, so the pointer
    // resting over the list never traps the page (#1987).
    await expect.poll(pageScrollTop).toBeGreaterThan(pageScroll)
    await modelOptions.evaluate((list) => list.style.removeProperty('max-height'))

    await modelInput.fill('4.1-mini')
    await expect(models).toHaveCount(1)
    await modelOptions.getByText('gpt-4.1-mini', { exact: true }).click()
    await expect(modelOptions.getByRole('radio', { name: 'gpt-4.1-mini', exact: true })).toBeChecked()
    await expect(modelInput).toHaveValue('')
    await expect(selectedModelName).toHaveText('gpt-4.1-mini')
    await modelInput.fill('local-custom-model')
    await page.getByRole('button', { name: 'Use local-custom-model' }).click()
    await expect(modelOptions.getByRole('radio', { name: 'local-custom-model' })).toBeChecked()
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    await page.reload()
    await expect(modelOptions.getByRole('radio', { name: 'local-custom-model' })).toBeChecked()

    const datedModel = 'gpt-4.1-mini-2025-04-14'
    await modelInput.fill(datedModel)
    await page.getByRole('button', { name: `Use ${datedModel}` }).click()
    await expect(selectedModelName).toHaveText(datedModel)
    await expect(modelOptions.getByRole('radio', { name: datedModel })).toHaveCount(0)
    await modelListMode.getByText('Advanced', { exact: true }).click()
    await expect(modelOptions.getByRole('radio', { name: datedModel })).toBeChecked()
    await modelInput.fill('2025-04-14')
    await expect(models).toHaveCount(1)
    await modelListMode.getByText('Basic', { exact: true }).click()
    await expect(models).toHaveCount(0)
    await expect(selectedModelName).toHaveText(datedModel)
    await modelInput.fill('')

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
