/* eslint-disable camelcase */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const mockListen = vi.fn()
const mockEmit = vi.fn()
const mockFetchStream = vi.fn()

vi.mock('@tauri-apps/api/event', () => ({
    listen: (...args: unknown[]) => mockListen(...args),
    emit: (...args: unknown[]) => mockEmit(...args),
}))

vi.mock('@/tauri/bindings', () => ({
    commands: {
        fetchStream: (...args: unknown[]) => mockFetchStream(...args),
    },
}))

import { fetchSSE } from './utils'

function streamOf(chunks: string[]) {
    const encoder = new TextEncoder()
    return new ReadableStream<Uint8Array>({
        start(controller) {
            chunks.forEach((chunk) => controller.enqueue(encoder.encode(chunk)))
            controller.close()
        },
    })
}

async function collectJSONStream(chunks: string[]) {
    const messages: unknown[] = []
    const fetcher = (async () => new Response(streamOf(chunks), { status: 200 })) as unknown as typeof fetch
    await fetchSSE('https://example.com/stream', {
        fetcher,
        isJSONStream: true,
        onMessage: async (msg) => {
            messages.push(JSON.parse(msg))
        },
        onError: () => undefined,
    })
    return messages
}

describe('fetchSSE with isJSONStream', () => {
    const a = { event_type: 'text-generation', text: 'foo' }
    const b = { event_type: 'text-generation', text: 'bar' }
    const c = { event_type: 'stream-end', is_finished: true }

    it('emits every object when one chunk holds several newline-delimited objects', async () => {
        const messages = await collectJSONStream([
            `${JSON.stringify(a)}\n${JSON.stringify(b)}\n`,
            `${JSON.stringify(c)}\n`,
        ])
        expect(messages).toEqual([a, b, c])
    })

    it('still joins an object that is split across chunks', async () => {
        const line = JSON.stringify(a)
        const messages = await collectJSONStream([line.slice(0, 10), `${line.slice(10)}\n${JSON.stringify(b)}`])
        expect(messages).toEqual([a, b])
    })

    it('emits a single object without a trailing newline', async () => {
        expect(await collectJSONStream([JSON.stringify(a)])).toEqual([a])
    })
})

describe('fetchSSE abort handling', () => {
    beforeEach(() => {
        mockListen.mockReset()
        mockEmit.mockReset()
        mockFetchStream.mockReset()
        delete (window as unknown as Record<string, unknown>)['__TAURI__']
    })

    afterEach(() => {
        delete (window as unknown as Record<string, unknown>)['__TAURI__']
    })

    it('throws AbortError immediately without calling fetcher when signal is already aborted', async () => {
        const controller = new AbortController()
        controller.abort()
        const fetcher = vi.fn()

        await expect(
            fetchSSE('https://example.com/stream', {
                fetcher: fetcher as unknown as typeof fetch,
                signal: controller.signal,
                onMessage: vi.fn(),
                onError: vi.fn(),
            })
        ).rejects.toMatchObject({ name: 'AbortError' })
        expect(fetcher).not.toHaveBeenCalled()
    })

    it('rejects with AbortError and skips commands.fetchStream on Tauri when pre-aborted or aborted mid-registration', async () => {
        ;(window as unknown as Record<string, unknown>)['__TAURI__'] = {}

        // Case 1: pre-aborted signal
        const preAborted = new AbortController()
        preAborted.abort()
        await expect(
            fetchSSE('https://example.com/stream', {
                signal: preAborted.signal,
                onMessage: vi.fn(),
                onError: vi.fn(),
            })
        ).rejects.toMatchObject({ name: 'AbortError' })
        expect(mockListen).not.toHaveBeenCalled()
        expect(mockFetchStream).not.toHaveBeenCalled()

        // Case 2: aborted while Tauri listeners are still registering
        const unlistenStatus = vi.fn()
        const unlistenChunk = vi.fn()
        let resolveStatus!: (fn: () => void) => void
        mockListen
            .mockImplementationOnce(() => new Promise<() => void>((resolve) => (resolveStatus = resolve)))
            .mockImplementationOnce(async () => unlistenChunk)

        const controller = new AbortController()
        const promise = fetchSSE('https://example.com/stream', {
            signal: controller.signal,
            onMessage: vi.fn(),
            onError: vi.fn(),
        })
        controller.abort()

        await expect(promise).rejects.toMatchObject({ name: 'AbortError' })
        expect(mockEmit).toHaveBeenCalledWith('abort-fetch-stream', expect.objectContaining({ id: expect.any(String) }))

        // Late-resolving listener must be cleaned up immediately and must never call commands.fetchStream
        resolveStatus(unlistenStatus)
        await new Promise((resolve) => setTimeout(resolve, 0))
        expect(unlistenStatus).toHaveBeenCalledTimes(1)
        expect(unlistenChunk).toHaveBeenCalledTimes(1)
        expect(mockFetchStream).not.toHaveBeenCalled()
    })
})
