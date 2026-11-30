import { webcrypto } from 'node:crypto'
import { defaultActionSettings } from '../src/common/webdav-action-settings'
import { encryptSettings } from '../src/common/webdav-sync'
import { expect, test } from './fixtures'
import { getOptionsPageUrl } from './common'

test('uploads and restores WebDAV settings from the extension options', async ({ page, extensionId }) => {
    // This origin already has a host permission in the production manifest.
    const url = 'https://api.openai.com/dav/'
    const appFolder = url + 'nextai-translator/'
    let directoryExists = false
    await page.route(appFolder, async (route) => {
        expect(route.request().method()).toBe('MKCOL')
        directoryExists = true
        await route.fulfill({ status: 201 })
    })
    const passphrase = 'browser test passphrase'
    let uploaded: string | undefined
    let remote: string | undefined
    let revision = 0
    await page.route(appFolder + 'nextai-settings.json', async (route) => {
        if (!directoryExists) {
            await route.fulfill({ status: 409 })
            return
        }
        if (route.request().method() === 'GET') {
            await route.fulfill(
                remote ? { status: 200, body: remote, headers: { ETag: `"${revision}"` } } : { status: 404 }
            )
            return
        }
        expect(route.request().method()).toBe('PUT')
        if (remote) {
            expect(route.request().headers()['if-match']).toBe(`"${revision}"`)
        } else {
            expect(route.request().headers()['if-none-match']).toBe('*')
        }
        uploaded = route.request().postData() ?? undefined
        remote = uploaded
        revision++
        await route.fulfill({ status: 201 })
    })
    await page.goto(getOptionsPageUrl(extensionId))
    await page.getByRole('tab', { name: 'WebDAV Sync' }).click()
    await page.locator('#webdav-url').fill(url)
    await page.locator('#webdav-passphrase').fill(passphrase)
    await page.getByRole('button', { name: 'Sync now' }).click()
    await expect(page.getByRole('status')).toHaveText('Settings synced.')
    expect(JSON.parse(uploaded!)).toMatchObject({
        version: 1,
        salt: expect.any(String),
        iv: expect.any(String),
        data: expect.any(String),
    })
    // Node 18 does not expose Web Crypto globally by default.
    if (!globalThis.crypto) {
        Object.defineProperty(globalThis, 'crypto', { value: webcrypto })
    }
    const futureAction = { syncId: 'custom:future', name: 'Unknown provider action', provider: 'FutureProvider' }
    remote = await encryptSettings(
        {
            autoTranslate: false,
            fontSize: 23,
            actionSettings: {
                actions: [
                    ...defaultActionSettings.actions,
                    futureAction,
                    { syncId: 'custom:test:1', name: 'Synced action' },
                ],
                defaultAction: 'custom:test:1',
            },
        },
        passphrase
    )
    revision++

    await page.getByRole('button', { name: 'Sync now' }).click()
    await expect
        .poll(() =>
            page.evaluate(
                () =>
                    new Promise<Record<string, unknown>>((resolve) => {
                        chrome.storage.sync.get(['autoTranslate', 'fontSize', 'defaultTranslateMode'], resolve)
                    })
            )
        )
        .toEqual({ autoTranslate: false, fontSize: 23, defaultTranslateMode: expect.stringMatching(/^\d+$/) })
    await expect(page.getByRole('status')).toHaveText('Settings synced.')
    const storedID = await page.evaluate(
        () =>
            new Promise<number>((resolve) => {
                chrome.storage.sync.get('defaultTranslateMode', ({ defaultTranslateMode }) =>
                    resolve(Number(defaultTranslateMode))
                )
            })
    )
    const retainedAction = await page.evaluate(
        () =>
            new Promise<{ syncId: string; id: number }>((resolve) => {
                chrome.runtime.sendMessage(
                    {
                        type: 'actionService',
                        method: 'create',
                        args: [{ name: 'Keep local action' }],
                    },
                    ({ result }) => resolve(result)
                )
            })
    )
    remote = await encryptSettings(
        {
            autoTranslate: false,
            fontSize: 23,
            actionSettings: { ...defaultActionSettings, actions: [...defaultActionSettings.actions, futureAction] },
        },
        passphrase
    )
    revision++
    await page.getByRole('button', { name: 'Sync now' }).click()
    await expect
        .poll(() =>
            page.evaluate(
                () =>
                    new Promise<string>((resolve) => {
                        chrome.storage.sync.get('defaultTranslateMode', ({ defaultTranslateMode }) =>
                            resolve(defaultTranslateMode)
                        )
                    })
            )
        )
        .toBe('translate')
    const actions = await page.evaluate(
        () =>
            new Promise<{ id: number; name: string }[]>((resolve) => {
                chrome.runtime.sendMessage({ type: 'actionService', method: 'list', args: [] }, ({ result }) =>
                    resolve(result)
                )
            })
    )
    expect(actions.some(({ id }) => id === storedID)).toBe(false)
    expect(actions.some(({ name }) => name === futureAction.name)).toBe(false)
    expect(actions.find(({ id }) => id === retainedAction.id)?.name).toBe('Keep local action')
})

test('requests permission for a new WebDAV host before making a network request', async ({ page, extensionId }) => {
    const origins = ['https://webdav.example.test/*']
    const url = 'https://webdav.example.test/settings.json'
    let requests = 0
    await page.route(url, async (route) => {
        requests++
        await route.abort()
    })
    await page.goto(getOptionsPageUrl(extensionId))
    await expect(page.getByRole('tab', { name: 'WebDAV Sync' })).toBeVisible()
    const hasPermission = await page.evaluate(
        (origins) =>
            new Promise<boolean>((resolve) => {
                chrome.permissions.contains({ origins }, resolve)
            }),
        origins
    )
    expect(hasPermission).toBe(false)
    // The permission dialog belongs to Chromium's native UI. Simulate denying it in headless CI.
    await page.evaluate(() => {
        Object.defineProperty(chrome.permissions, 'request', {
            value: (permissions: chrome.permissions.Permissions, callback: (granted: boolean) => void) => {
                document.documentElement.dataset.webdavRequestedOrigins = JSON.stringify(permissions.origins)
                callback(false)
            },
        })
    })
    await page.getByRole('tab', { name: 'WebDAV Sync' }).click()
    await page.locator('#webdav-url').fill(url)
    await page.locator('#webdav-passphrase').fill('short')
    await page.getByRole('button', { name: 'Sync now' }).click()
    await expect(page.getByRole('status')).toHaveText('Use an encryption passphrase of at least 12 characters.')
    await expect(page.locator('html')).not.toHaveAttribute('data-webdav-requested-origins', /./)
    await page.locator('#webdav-username').fill('invalid:username')
    await page.locator('#webdav-passphrase').fill('browser test passphrase')
    await page.getByRole('button', { name: 'Sync now' }).click()
    await expect(page.getByRole('status')).toHaveText('Enter valid WebDAV credentials.')
    await expect(page.locator('html')).not.toHaveAttribute('data-webdav-requested-origins', /./)
    await page.locator('#webdav-username').fill('')
    await page.locator('#webdav-passphrase').fill('browser test passphrase')
    await page.getByRole('button', { name: 'Sync now' }).click()
    await expect(page.getByRole('status')).toHaveText('Allow access to this WebDAV host to sync settings.')
    await expect(page.locator('html')).toHaveAttribute('data-webdav-requested-origins', JSON.stringify(origins))
    expect(requests).toBe(0)
})
