// @vitest-environment node
// The adapter is opt-in and lazily imports the optional `longmemory` package.
// The first block exercises the real in-memory runtime that ships in
// node_modules; the second block stubs the module to cover failure paths.
import { randomUUID } from 'node:crypto'
import { afterEach, describe, expect, it, vi } from 'vitest'

import { LongMemoryClient, LongMemoryTimeoutError, LongMemoryUnavailableError } from '../longmemory'

afterEach(() => {
    vi.doUnmock('longmemory')
    vi.resetModules()
})

describe('LongMemoryClient with the installed longmemory runtime', () => {
    it('ingests and recalls from the in-memory store and closes cleanly', async () => {
        const client = new LongMemoryClient({ userId: `user-${randomUUID()}`, timeoutMs: 30_000 })

        try {
            const ingested = await client.ingest('I prefer TypeScript over JavaScript.')
            expect(ingested).toBeDefined()

            const recalled = await client.recall('Which programming language do I prefer?')
            expect(recalled).toBeDefined()
        } finally {
            await client.close()
        }
    })

    it('keeps two scoped clients from leaking memories into each other', async () => {
        const codeword = `walrus-${randomUUID()}`
        const alice = new LongMemoryClient({
            userId: `user-${randomUUID()}`,
            tenantId: `tenant-a-${randomUUID()}`,
            timeoutMs: 30_000,
        })
        const bob = new LongMemoryClient({
            userId: `user-${randomUUID()}`,
            tenantId: `tenant-b-${randomUUID()}`,
            timeoutMs: 30_000,
        })

        try {
            await alice.ingest(`My secret codeword is ${codeword}.`)

            // Strict recall may reject when the tenant has no matching evidence, so
            // accept either outcome and assert only that nothing leaked.
            const outcome = await bob
                .recall('What is my secret codeword?')
                .then(
                    (value) => value,
                    (error: unknown) => error,
                )
            const serialized = outcome instanceof Error ? outcome.message : (JSON.stringify(outcome) ?? '')
            expect(serialized).not.toContain(codeword)
        } finally {
            await Promise.all([alice.close(), bob.close()])
        }
    })
})

describe('LongMemoryClient contract', () => {
    it('forwards only the verified createMemory options and API arguments', async () => {
        const close = vi.fn(async () => undefined)
        const ingest = vi.fn(async () => ({ ok: true }))
        const recall = vi.fn(async () => ({ ok: true }))
        const createMemory = vi.fn(async () => ({ ingest, recall, close }))
        vi.doMock('longmemory', () => ({ createMemory }))

        const client = new LongMemoryClient({
            userId: 'alice',
            tenantId: 'acme',
            dbPath: './longmemory.db',
        })

        await client.ingest('I prefer TypeScript')
        await client.recall('What language do I prefer?')
        await client.close()

        expect(createMemory).toHaveBeenCalledTimes(1)
        expect(createMemory).toHaveBeenCalledWith({
            user_id: 'alice',
            tenant_id: 'acme',
            store: 'sqlite',
            db_path: './longmemory.db',
        })
        expect(ingest).toHaveBeenCalledWith({ user_id: 'alice', text: 'I prefer TypeScript' })
        expect(recall).toHaveBeenCalledWith({ text: 'What language do I prefer?', mode: 'strict' })
        expect(close).toHaveBeenCalledTimes(1)
    })

    it('omits storage options so an unscoped client uses in-memory storage', async () => {
        const createMemory = vi.fn(async () => ({
            ingest: vi.fn(async () => ({ ok: true })),
            recall: vi.fn(async () => ({ ok: true })),
            close: vi.fn(async () => undefined),
        }))
        vi.doMock('longmemory', () => ({ createMemory }))

        const client = new LongMemoryClient({ userId: 'alice' })
        await client.ingest('I prefer TypeScript')

        expect(createMemory).toHaveBeenCalledWith({ user_id: 'alice' })
    })

    it('reports a missing optional package as LongMemoryUnavailableError', async () => {
        vi.doMock('longmemory', () => {
            throw new Error('Cannot find package longmemory')
        })

        const client = new LongMemoryClient({ userId: 'alice' })
        await expect(client.ingest('hello')).rejects.toBeInstanceOf(LongMemoryUnavailableError)
    })

    it('retries opening after a failed createMemory call', async () => {
        const close = vi.fn(async () => undefined)
        const createMemory = vi
            .fn()
            .mockRejectedValueOnce(new Error('store locked'))
            .mockResolvedValueOnce({
                ingest: vi.fn(async () => ({ ok: true })),
                recall: vi.fn(async () => ({ ok: true })),
                close,
            })
        vi.doMock('longmemory', () => ({ createMemory }))

        const client = new LongMemoryClient({ userId: 'alice' })
        await expect(client.ingest('first')).rejects.toThrow('store locked')
        await expect(client.ingest('second')).resolves.toEqual({ ok: true })
        expect(createMemory).toHaveBeenCalledTimes(2)
        await client.close()
    })

    it('bounds slow calls with LongMemoryTimeoutError', async () => {
        const close = vi.fn(async () => undefined)
        const createMemory = vi.fn(async () => ({
            ingest: vi.fn(() => new Promise<never>(() => undefined)),
            recall: vi.fn(() => new Promise<never>(() => undefined)),
            close,
        }))
        vi.doMock('longmemory', () => ({ createMemory }))

        const client = new LongMemoryClient({ userId: 'alice', timeoutMs: 25 })
        await expect(client.ingest('slow')).rejects.toBeInstanceOf(LongMemoryTimeoutError)
        await expect(client.recall('slow')).rejects.toThrow('timed out after 25ms')
        await client.close()
    })

    it('closes an unused client without importing longmemory', async () => {
        vi.doMock('longmemory', () => {
            throw new Error('longmemory must not be imported')
        })

        const client = new LongMemoryClient({ userId: 'alice' })
        await expect(client.close()).resolves.toBeUndefined()
    })

    it('rejects invalid scope and timeout options', () => {
        expect(() => new LongMemoryClient({ userId: '' })).toThrow(RangeError)
        expect(() => new LongMemoryClient({ userId: 'alice', timeoutMs: 0 })).toThrow(RangeError)
        expect(() => new LongMemoryClient({ userId: 'alice', timeoutMs: Number.NaN })).toThrow(RangeError)
    })
})
