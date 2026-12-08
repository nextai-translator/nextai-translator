import { expect, test } from './fixtures'
import { getOptionsPageUrl } from './common'

// Verify that switching providers populates the visible model picker.
const geminiKey = process.env.GEMINI_API_KEY

test.skip(!geminiKey, 'requires GEMINI_API_KEY env var')

test('Gemini models appear after switching providers', async ({ page, extensionId }) => {
    await page.goto(getOptionsPageUrl(extensionId))
    await page.evaluate(() => new Promise<void>((resolve) => chrome.storage.sync.set({}, () => resolve())))
    await page.reload()
    await expect(page.getByTestId('settings-container')).toBeVisible()

    // i18n is the first visible select; the provider selector follows it.
    await page.locator('[data-baseweb="select"]:visible').nth(1).click()
    await page.locator('[role="option"]', { hasText: 'Gemini' }).first().click()

    const keyInput = page.locator('input[type="password"]:visible').first()
    await keyInput.fill(geminiKey!)

    const modelGroup = page.getByRole('radiogroup', { name: 'API Model', exact: true })
    await expect(modelGroup.getByRole('radio', { name: /Gemini/i }).first()).toBeVisible({ timeout: 15000 })
    expect(await modelGroup.getByRole('radio').count()).toBeGreaterThan(3)
    // Radio names are display names ("Gemini 2.0 Flash"), not model IDs.
    await expect(
        modelGroup.getByRole('radio', { name: /\b(?:tts|embedding|imagen|veo)\b|gemini[ -]2\.0/i })
    ).toHaveCount(0)
})
