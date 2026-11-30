import path from 'node:path'
import type { Page } from '@playwright/test'
import { expect, test } from './fixtures'
import { getOptionsPageUrl, selectExampleText } from './common'
import {
    dragRegionSelector,
    popupCardInnerContainerId,
    popupThumbID,
} from '../src/browser-extension/content_script/consts'

const cardSelector = '#' + popupCardInnerContainerId

async function openSelection(page: Page) {
    await selectExampleText(page)
    await page.locator('#' + popupThumbID).click()
}

async function dragCompactLookup(page: Page) {
    const card = page.locator(cardSelector)
    const header = card.locator(dragRegionSelector).first()
    const start = (await header.boundingBox())!
    const before = (await card.boundingBox())!
    const dx = 100
    const dy = 70
    await page.mouse.move(start.x + 30, start.y + start.height / 2)
    await page.mouse.down()
    await page.mouse.move(start.x + 30 + dx, start.y + start.height / 2 + dy, { steps: 5 })
    await page.mouse.up()
    await expect.poll(async () => (await card.boundingBox())?.x).toBeCloseTo(before.x + dx, 0)
    await expect.poll(async () => (await card.boundingBox())?.y).toBeCloseTo(before.y + dy, 0)
}

test.beforeEach(async ({ page, extensionId }) => {
    await page.goto(getOptionsPageUrl(extensionId))
    await page.evaluate(() =>
        chrome.storage.sync.set({
            useCompactLookup: true,
            alwaysShowIcons: true,
            autoTranslate: false,
            languageDetectionEngine: 'local',
        })
    )
    await page.goto(`file:${path.join(__dirname, 'test.html')}`)
    await openSelection(page)
})

test('drags compact lookup and keeps it open only while pinned', async ({ page }) => {
    const card = page.locator(cardSelector)
    const pin = card.getByRole('button', { name: 'Pin', exact: true })
    await expect(pin).toHaveAttribute('aria-pressed', 'false')
    await dragCompactLookup(page)

    await pin.click()
    await expect(pin).toHaveAttribute('aria-pressed', 'true')
    const position = await card.boundingBox()
    await page.mouse.click(0, 0)
    await expect(card).toBeVisible()
    expect(await card.boundingBox()).toEqual(position)

    await pin.press('Space')
    await expect(pin).toHaveAttribute('aria-pressed', 'false')
    await page.mouse.click(0, 0)
    await expect(card).toHaveCount(0)
})

test('expands a pinned compact lookup with the latest selection and keeps its position', async ({ page }) => {
    const card = page.locator(cardSelector)
    await card.getByRole('button', { name: 'Pin', exact: true }).click()
    await dragCompactLookup(page)
    const before = (await card.boundingBox())!

    // A new selection uses the existing pinned card.
    await page.getByTestId('example-text').evaluate((element) => {
        element.textContent = 'Another selection'
    })
    await openSelection(page)
    await expect.poll(async () => (await card.boundingBox())?.x).toBeCloseTo(before.x, 0)

    await card.getByRole('button', { name: 'Open full translator' }).click()
    await expect(card.locator('textarea').first()).toHaveValue('Another selection')
    await expect(card).toHaveCount(1)
    await expect.poll(async () => (await card.boundingBox())?.x).toBeCloseTo(before.x, 0)
    await expect.poll(async () => (await card.boundingBox())?.y).toBeCloseTo(before.y, 0)
    await page.mouse.click(0, 0)
    await expect(card).toBeVisible()

    await page.getByTestId('titlebar-close-btn').click()
    await expect(card).toHaveCount(0)
    await openSelection(page)
    await expect(card.getByRole('button', { name: 'Open full translator' })).toBeVisible()
})
