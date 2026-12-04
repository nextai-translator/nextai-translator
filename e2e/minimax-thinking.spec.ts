import { getOptionsPageUrl } from './common'
import { expect, test } from './fixtures'

test('MiniMax M4 thinking levels follow the model selection and persist', async ({ page, extensionId }) => {
    await page.goto(getOptionsPageUrl(extensionId))
    await page.evaluate(
        () =>
            new Promise<void>((resolve) =>
                chrome.storage.sync.set(
                    {
                        provider: 'MiniMax',
                        miniMaxAPIKey: 'test-only',
                        miniMaxAPIModel: 'MiniMax-M3',
                        thinkingEnabled: false,
                    },
                    resolve
                )
            )
    )
    await page.reload()
    const models = page.getByRole('radiogroup', { name: 'API Model', exact: true })
    const thinking = page.getByRole('radiogroup', { name: 'Thinking Level', exact: true })
    await expect(models.getByRole('radio', { name: 'MiniMax-M3', exact: true })).toBeChecked()
    await expect(thinking).toHaveCount(0)
    await models.getByRole('radio', { name: 'MiniMax-M4', exact: true }).click()
    await expect(page.getByText('MiniMax-M4 always thinks. Its default level is Maximum.')).toBeVisible()
    await expect(thinking.getByRole('radio')).toHaveCount(6)
    await expect(thinking.getByRole('radio', { name: 'Provider default' })).toBeChecked()
    await thinking.getByRole('radio', { name: 'Extra high' }).click()
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    await expect
        .poll(() =>
            page.evaluate(
                () =>
                    new Promise((resolve) =>
                        chrome.storage.sync.get(['miniMaxM4ThinkingLevel', 'thinkingEnabled'], resolve)
                    )
            )
        )
        .toEqual({ miniMaxM4ThinkingLevel: 'xhigh', thinkingEnabled: false })
    await page.reload()
    await expect(thinking.getByRole('radio', { name: 'Extra high' })).toBeChecked()
    await models.getByRole('radio', { name: 'MiniMax-M3', exact: true }).click()
    await expect(thinking).toHaveCount(0)
})
