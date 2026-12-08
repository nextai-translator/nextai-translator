import { beforeEach, describe, expect, it, vi } from 'vitest'
import { actionInternalService } from './action'
import { Action, getLocalDB } from './db'
import { getActionSettings, isSyncedAction } from '../webdav-action-settings'

vi.mock('./db', () => ({
    getLocalDB: vi.fn(),
}))

describe('actionInternalService null clear sentinels', () => {
    const put = vi.fn()
    const add = vi.fn()
    const count = vi.fn()
    const bulkPut = vi.fn()
    const toArray = vi.fn()

    beforeEach(() => {
        vi.clearAllMocks()
        put.mockResolvedValue(1)
        add.mockResolvedValue(10)
        count.mockResolvedValue(5)
        bulkPut.mockResolvedValue(undefined)
        toArray.mockResolvedValue([])
        vi.mocked(getLocalDB).mockReturnValue({
            action: {
                put,
                add,
                count,
                bulkPut,
                where: () => ({ between: () => ({ toArray }) }),
            },
            transaction: async (_mode: string, _table: unknown, fn: () => Promise<unknown>) => await fn(),
        } as unknown as ReturnType<typeof getLocalDB>)
    })

    const existingAction: Action = {
        id: 1,
        idx: 0,
        mode: 'translate',
        name: 'Translate',
        provider: 'Claude',
        apiModel: 'claude-opus-5-5',
        thinking: true,
        thinkingLevel: 'xhigh',
        createdAt: '100',
        updatedAt: '100',
    }

    it('deletes null-cleared fields after MV3 JSON round-trip', async () => {
        const serializedOpt = JSON.parse(
            JSON.stringify({
                provider: null,
                apiModel: null,
                thinking: null,
                thinkingLevel: null,
            })
        )
        const updated = await actionInternalService.update(existingAction, serializedOpt)

        expect('provider' in updated).toBe(false)
        expect('apiModel' in updated).toBe(false)
        expect('thinking' in updated).toBe(false)
        expect('thinkingLevel' in updated).toBe(false)
        expect(updated.name).toBe('Translate')
        expect(put).toHaveBeenCalledWith(updated)
    })

    it('preserves unrelated fields on partial updates such as reordering idx', async () => {
        const updated = await actionInternalService.update(existingAction, { idx: 2 })

        expect(updated.idx).toBe(2)
        expect(updated.provider).toBe('Claude')
        expect(updated.apiModel).toBe('claude-opus-5-5')
        expect(updated.thinking).toBe(true)
        expect(updated.thinkingLevel).toBe('xhigh')
    })

    it('keeps explicit thinking: false while clearing thinkingLevel via null', async () => {
        const serializedOpt = JSON.parse(JSON.stringify({ thinking: false, thinkingLevel: null }))
        const updated = await actionInternalService.update(existingAction, serializedOpt)

        expect(updated.thinking).toBe(false)
        expect('thinkingLevel' in updated).toBe(false)
        const snapshot = getActionSettings([updated], 'translate')
        expect(isSyncedAction(snapshot.actions[0])).toBe(true)
    })

    it('normalizes null optional fields to undefined on create so synced actions stay valid', async () => {
        const created = await actionInternalService.create({
            name: 'Custom Claude',
            provider: 'Claude',
            apiModel: null as unknown as undefined,
            thinking: null as unknown as undefined,
            thinkingLevel: null as unknown as undefined,
        })

        expect(created.apiModel).toBeUndefined()
        expect(created.thinking).toBeUndefined()
        expect(created.thinkingLevel).toBeUndefined()
        const snapshot = getActionSettings([created], 'translate')
        expect(isSyncedAction(snapshot.actions[0])).toBe(true)
    })
})
