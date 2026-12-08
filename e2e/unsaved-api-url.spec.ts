import http from 'node:http'
import type { AddressInfo } from 'node:net'
import type { Page } from '@playwright/test'
import { getOptionsPageUrl } from './common'
import { expect, test } from './fixtures'

// A local stand-in for a Gemini endpoint. It serves one model and records every API key it is sent.
// Only the display name tells two endpoints apart: a chip that shows the bare ID is the selected value,
// which stays on screen without any list.
async function startEndpoint(displayName: string) {
    const keys: string[] = []
    const server = http.createServer((req, res) => {
        res.setHeader('Access-Control-Allow-Origin', '*')
        res.setHeader('Access-Control-Allow-Headers', '*')
        res.setHeader('Access-Control-Allow-Private-Network', 'true')
        if (req.method === 'OPTIONS') {
            res.writeHead(204).end()
            return
        }
        keys.push(new URL(req.url ?? '', 'http://localhost').searchParams.get('key') ?? '')
        res.setHeader('Content-Type', 'application/json')
        res.end(
            JSON.stringify({
                models: [{ name: 'models/gemini-e2e', displayName, supportedGenerationMethods: ['generateContent'] }],
            })
        )
    })
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
    const url = `http://127.0.0.1:${(server.address() as AddressInfo).port}`
    return { url, keys, close: () => server.close() }
}

function stored(page: Page, keys: string[]) {
    return page.evaluate((names) => new Promise((resolve) => chrome.storage.sync.get(names, resolve)), keys)
}

async function openSettings(page: Page, extensionId: string, settings: Record<string, string>) {
    await page.goto(getOptionsPageUrl(extensionId))
    await page.evaluate((items) => new Promise<void>((resolve) => chrome.storage.sync.set(items, resolve)), {
        provider: 'Gemini',
        ...settings,
    })
    await page.reload()
}

// A stored OpenAI key is what turns on saving when a field loses focus.
const existingUser = (geminiAPIURL: string) => ({ apiKeys: 'test-only', geminiAPIKey: 'old-key', geminiAPIURL })

test('a new API key is never sent to, or saved with, the old API URL', async ({ page, extensionId }) => {
    const oldEndpoint = await startEndpoint('Old endpoint model')
    const newEndpoint = await startEndpoint('New endpoint model')
    try {
        await openSettings(page, extensionId, existingUser(oldEndpoint.url))
        const models = page.getByRole('radiogroup', { name: 'API Model', exact: true })
        await expect(models.getByRole('radio', { name: 'Old endpoint model' })).toBeVisible()

        // Edit the URL, then the key, without saving: the old endpoint's list is withdrawn.
        await page.getByRole('textbox', { name: 'API URL' }).fill(newEndpoint.url)
        await expect(models.getByRole('radio', { name: 'Old endpoint model' })).toHaveCount(0)
        await page.locator('input[type="password"]:visible').first().fill('new-key')

        // Leaving the model picker saves the form. The model lands in storage; the key and URL must not.
        const search = page.getByRole('textbox', { name: 'Search or enter a model ID' }).first()
        await search.fill('gemini-typed-model')
        await search.press('Enter')
        await search.blur()
        await expect.poll(() => stored(page, ['geminiAPIModel'])).toEqual({ geminiAPIModel: 'gemini-typed-model' })
        expect(await stored(page, ['geminiAPIKey', 'geminiAPIURL'])).toEqual({
            geminiAPIKey: 'old-key',
            geminiAPIURL: oldEndpoint.url,
        })
        expect(newEndpoint.keys).toEqual([])

        // Save stores the pair together and loads the new endpoint's list with the new key.
        await page.getByRole('button', { name: 'Save', exact: true }).click()
        await expect(models.getByRole('radio', { name: 'New endpoint model' })).toBeVisible()
        expect(await stored(page, ['geminiAPIKey', 'geminiAPIURL'])).toEqual({
            geminiAPIKey: 'new-key',
            geminiAPIURL: newEndpoint.url,
        })
        expect(new Set(newEndpoint.keys)).toEqual(new Set(['new-key']))
        expect(new Set(oldEndpoint.keys)).toEqual(new Set(['old-key']))
    } finally {
        oldEndpoint.close()
        newEndpoint.close()
    }
})

test('turning on a per-action model does not pick a model by itself', async ({ page, extensionId }) => {
    const endpoint = await startEndpoint('Listed first')
    try {
        await openSettings(page, extensionId, existingUser(endpoint.url))
        await page.getByRole('group', { name: 'Use custom model for this action' }).locator('label').click()

        const actionModels = page.getByRole('radiogroup', { name: 'Action Model', exact: true })
        const listed = actionModels.getByRole('radio', { name: 'Listed first' })
        await expect(listed).toBeVisible()
        // Give a default selection time to happen: it would follow the list within a frame.
        await page.waitForTimeout(500)
        await expect(listed).not.toBeChecked()
        await expect(page.getByText('Using global settings')).toBeVisible()

        await listed.check()
        await expect(page.getByText('Using global settings')).toHaveCount(0)
    } finally {
        endpoint.close()
    }
})

test('a new user with a custom API URL starts from the built-in list and can save', async ({ page, extensionId }) => {
    const endpoint = await startEndpoint('Custom endpoint model')
    try {
        await openSettings(page, extensionId, {})
        const models = page.getByRole('radiogroup', { name: 'API Model', exact: true })
        // No key yet: the built-in list is there and its first model is the default.
        await expect(models.getByRole('radio', { name: 'gemini-flash-latest', exact: true })).toBeChecked()

        await page.getByRole('textbox', { name: 'API URL' }).fill(endpoint.url)
        await page.locator('input[type="password"]:visible').first().fill('new-key')
        expect(endpoint.keys).toEqual([])
        await page.getByRole('button', { name: 'Save', exact: true }).click()

        await expect(models.getByRole('radio', { name: 'Custom endpoint model' })).toBeVisible()
        expect(await stored(page, ['geminiAPIKey', 'geminiAPIModel', 'geminiAPIURL'])).toEqual({
            geminiAPIKey: 'new-key',
            geminiAPIModel: 'gemini-flash-latest',
            geminiAPIURL: endpoint.url,
        })
        expect(new Set(endpoint.keys)).toEqual(new Set(['new-key']))
    } finally {
        endpoint.close()
    }
})
