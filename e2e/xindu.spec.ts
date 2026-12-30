import { getOptionsPageUrl } from './common'
import { expect, test } from './fixtures'

test('Xindu discovers models and saves the selected model in extension settings', async ({
    context,
    page,
    extensionId,
}) => {
    // The extension fetches models from its service worker, outside page.route.
    const worker = context.serviceWorkers().find((item) => item.url().startsWith(`chrome-extension://${extensionId}/`))!
    await worker.evaluate(() => {
        const original = globalThis.fetch
        globalThis.fetch = async (input, init) => {
            const url = input instanceof Request ? input.url : String(input)
            if (new URL(url).origin !== 'https://xindu.xyz') return original(input, init)
            const request = new Request(input, init)
            if (request.method !== 'GET' || url !== 'https://xindu.xyz/v1/models') throw new Error('Unexpected request')
            if (request.headers.get('Authorization') !== 'Bearer test-only') throw new Error('Unexpected key')
            const data = [{ id: 'gpt-6.3-astra' }, { id: 'claude-opus-5-6' }, { id: 'gemini-4-argon' }]
            return new Response(JSON.stringify({ data }), { headers: { 'Content-Type': 'application/json' } })
        }
    })
    await page.goto(getOptionsPageUrl(extensionId))
    await expect(page.getByTestId('settings-container')).toBeVisible()
    await page.locator('[data-baseweb="select"]:visible').nth(1).click()
    await page.getByRole('option', { name: 'Xindu', exact: true }).click()
    await expect(page.getByRole('link', { name: 'Xindu Page' })).toHaveAttribute('href', 'https://xindu.xyz')
    await page.locator('input[type="password"]:visible').first().fill('test-only')
    const models = page.getByRole('radiogroup', { name: 'API Model', exact: true })
    await expect(models.getByRole('radio')).toHaveCount(3)
    const selected = models.getByRole('radio', { name: 'gemini-4-argon', exact: true })
    await selected.click()
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    await expect
        .poll(() =>
            page.evaluate(
                () =>
                    new Promise((resolve) =>
                        chrome.storage.sync.get(['provider', 'xinduAPIModel', 'xinduAPIKey'], resolve)
                    )
            )
        )
        .toEqual({ provider: 'Xindu', xinduAPIModel: 'gemini-4-argon', xinduAPIKey: 'test-only' })
    await page.reload()
    await expect(selected).toBeChecked()
})
