import { getOptionsPageUrl } from './common'
import { expect, test } from './fixtures'

test('disabling a per-action model clears the saved overrides after reloading the extension', async ({
    page,
    extensionId,
}) => {
    await page.context().route(/^https?:\/\//, (route) => route.abort())
    await page.goto(getOptionsPageUrl(extensionId))
    await page.evaluate(() => chrome.storage.sync.set({ i18n: 'en' }))
    await page.reload()
    const section = page.getByRole('group', { name: 'Per-Action Model', exact: true })
    await expect(section).toBeVisible()

    const initial = await page.evaluate(async () => {
        const { result: actions } = await chrome.runtime.sendMessage({
            type: 'actionService',
            method: 'list',
            args: [],
        })
        const action = actions[0]
        const { result } = await chrome.runtime.sendMessage({
            type: 'actionService',
            method: 'update',
            args: [
                action,
                {
                    provider: 'Claude',
                    apiModel: 'test-only-model',
                    thinking: true,
                    thinkingLevel: 'high',
                    rolePrompt: 'Keep this prompt',
                },
            ],
        })
        const { result: other } = await chrome.runtime.sendMessage({
            type: 'actionService',
            method: 'update',
            args: [
                actions[1],
                {
                    provider: 'Claude',
                    apiModel: 'other-test-model',
                    thinking: false,
                },
            ],
        })
        return { action: result, other }
    })
    await page.reload()

    const toggle = section.getByRole('group', { name: 'Use custom model for this action' }).getByRole('checkbox')
    await expect(toggle).toBeChecked()
    await toggle.press('Space')
    await expect(toggle).not.toBeChecked()

    // Verify through the real extension background service and IndexedDB, not just local UI state.
    await expect
        .poll(() =>
            page.evaluate(
                async ({ id, otherId }) => {
                    const { result } = await chrome.runtime.sendMessage({
                        type: 'actionService',
                        method: 'get',
                        args: [id],
                    })
                    const { result: other } = await chrome.runtime.sendMessage({
                        type: 'actionService',
                        method: 'get',
                        args: [otherId],
                    })
                    return {
                        hasOverrides: ['provider', 'apiModel', 'thinking', 'thinkingLevel'].some(
                            (key) => result[key] !== undefined
                        ),
                        name: result.name,
                        rolePrompt: result.rolePrompt,
                        idx: result.idx,
                        createdAt: result.createdAt,
                        other,
                    }
                },
                { id: initial.action.id, otherId: initial.other.id }
            )
        )
        .toEqual({
            hasOverrides: false,
            name: initial.action.name,
            rolePrompt: 'Keep this prompt',
            idx: initial.action.idx,
            createdAt: initial.action.createdAt,
            other: initial.other,
        })

    await page.reload()
    await expect(toggle).not.toBeChecked()
    await expect(section.getByText('Using global settings')).toBeVisible()
})
