/* eslint-disable camelcase */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const tauri = vi.hoisted(() => ({
    listen: vi.fn(),
    emit: vi.fn(),
    fetchStream: vi.fn(),
}))

vi.mock('@tauri-apps/api/event', () => ({ listen: tauri.listen, emit: tauri.emit }))
vi.mock('@/tauri/bindings', () => ({ commands: { fetchStream: tauri.fetchStream }, events: {} }))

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

describe('fetchSSE abort', () => {
    it('rejects with an AbortError without fetching when the signal is already aborted', async () => {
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

    it('cancels a body that never ends and rejects with an AbortError, whatever the abort reason', async () => {
        const controller = new AbortController()
        const cancel = vi.fn()
        const body = new ReadableStream<Uint8Array>({
            start(streamController) {
                streamController.enqueue(new TextEncoder().encode('data: one\n\n'))
            },
            cancel,
        })
        const messages: string[] = []

        await expect(
            fetchSSE('https://example.com/stream', {
                fetcher: (async () => new Response(body, { status: 200 })) as unknown as typeof fetch,
                signal: controller.signal,
                onMessage: async (msg) => {
                    messages.push(msg)
                    controller.abort('stop')
                },
                onError: vi.fn(),
            })
        ).rejects.toMatchObject({ name: 'AbortError' })
        expect(messages).toEqual(['one'])
        expect(cancel).toHaveBeenCalledTimes(1)
    })

    it('does not report the error body of a request that was aborted while it was read', async () => {
        const controller = new AbortController()
        const onError = vi.fn()
        const fetcher = async () => ({
            status: 500,
            json: async () => {
                controller.abort()
                return { error: 'too late' }
            },
        })

        await expect(
            fetchSSE('https://example.com/stream', {
                fetcher: fetcher as unknown as typeof fetch,
                signal: controller.signal,
                onMessage: vi.fn(),
                onError,
            })
        ).rejects.toMatchObject({ name: 'AbortError' })
        expect(onError).not.toHaveBeenCalled()
    })
})

describe('fetchSSE on the desktop app', () => {
    type Listener = (event: { payload: Record<string, unknown> }) => void
    const url = 'https://example.com/stream'
    const flush = () => new Promise((resolve) => setTimeout(resolve, 0))

    function mockStream() {
        const listeners: Record<string, Listener> = {}
        const unlisten: Record<string, ReturnType<typeof vi.fn>> = {
            'fetch-stream-status-code': vi.fn(),
            'fetch-stream-chunk': vi.fn(),
        }
        let finish: () => void = () => undefined
        tauri.listen.mockImplementation(async (event: string, listener: Listener) => {
            listeners[event] = listener
            return unlisten[event]
        })
        tauri.fetchStream.mockImplementation(
            () =>
                new Promise((resolve) => {
                    finish = () => resolve({ status: 'ok', data: '' })
                })
        )
        return {
            unlisten,
            finish: () => finish(),
            id: () => tauri.fetchStream.mock.calls[0][0] as string,
            send: (event: string, payload: Record<string, unknown>) => listeners[event]({ payload }),
        }
    }

    beforeEach(() => {
        tauri.listen.mockReset()
        tauri.emit.mockReset()
        tauri.fetchStream.mockReset()
        ;(window as unknown as Record<string, unknown>).__TAURI__ = {}
    })

    afterEach(() => {
        delete (window as unknown as Record<string, unknown>).__TAURI__
    })

    it('delivers the status and the chunks, then releases its listeners', async () => {
        const stream = mockStream()
        const onStatusCode = vi.fn()
        const messages: string[] = []
        const promise = fetchSSE(url, {
            onStatusCode,
            onMessage: async (msg) => {
                messages.push(msg)
            },
            onError: vi.fn(),
        })
        await flush()

        stream.send('fetch-stream-status-code', { id: stream.id(), status: 200 })
        stream.send('fetch-stream-chunk', { id: stream.id(), data: 'data: hello\n\n', done: false, status: 200 })
        stream.finish()

        await expect(promise).resolves.toBeUndefined()
        expect(onStatusCode).toHaveBeenCalledWith(200)
        expect(messages).toEqual(['hello'])
        expect(stream.unlisten['fetch-stream-status-code']).toHaveBeenCalledTimes(1)
        expect(stream.unlisten['fetch-stream-chunk']).toHaveBeenCalledTimes(1)
    })

    it('rejects with an AbortError and dispatches nothing when the signal is already aborted', async () => {
        const controller = new AbortController()
        controller.abort()

        await expect(
            fetchSSE(url, { signal: controller.signal, onMessage: vi.fn(), onError: vi.fn() })
        ).rejects.toMatchObject({ name: 'AbortError' })
        expect(tauri.listen).not.toHaveBeenCalled()
        expect(tauri.fetchStream).not.toHaveBeenCalled()
        expect(tauri.emit).not.toHaveBeenCalled()
    })

    it('aborts a running stream: an AbortError, one abort event, and no chunk after it', async () => {
        const stream = mockStream()
        const controller = new AbortController()
        const onMessage = vi.fn()
        const promise = fetchSSE(url, { signal: controller.signal, onMessage, onError: vi.fn() })
        await flush()

        controller.abort('stop')

        await expect(promise).rejects.toMatchObject({ name: 'AbortError' })
        expect(tauri.emit).toHaveBeenCalledTimes(1)
        expect(tauri.emit).toHaveBeenCalledWith('abort-fetch-stream', { id: stream.id() })
        expect(stream.unlisten['fetch-stream-status-code']).toHaveBeenCalledTimes(1)
        expect(stream.unlisten['fetch-stream-chunk']).toHaveBeenCalledTimes(1)

        stream.send('fetch-stream-chunk', { id: stream.id(), data: 'data: late\n\n', done: false, status: 200 })
        expect(onMessage).not.toHaveBeenCalled()
    })

    it('never reaches Rust when aborted while the listeners are still registering', async () => {
        const unlistenStatus = vi.fn()
        const unlistenChunk = vi.fn()
        let registerStatus: (unlisten: () => void) => void = () => undefined
        tauri.listen
            .mockImplementationOnce(
                () =>
                    new Promise((resolve) => {
                        registerStatus = resolve
                    })
            )
            .mockImplementationOnce(async () => unlistenChunk)
        const controller = new AbortController()
        const promise = fetchSSE(url, { signal: controller.signal, onMessage: vi.fn(), onError: vi.fn() })

        controller.abort()

        await expect(promise).rejects.toMatchObject({ name: 'AbortError' })
        registerStatus(unlistenStatus)
        await flush()
        expect(unlistenStatus).toHaveBeenCalledTimes(1)
        expect(unlistenChunk).toHaveBeenCalledTimes(1)
        expect(tauri.fetchStream).not.toHaveBeenCalled()
        expect(tauri.emit).not.toHaveBeenCalled()
    })

    it('releases the listener that did register when the other one fails', async () => {
        const unlistenChunk = vi.fn()
        tauri.listen
            .mockImplementationOnce(async () => {
                throw new Error('ipc is down')
            })
            .mockImplementationOnce(async () => unlistenChunk)
        const controller = new AbortController()

        await expect(
            fetchSSE(url, { signal: controller.signal, onMessage: vi.fn(), onError: vi.fn() })
        ).rejects.toThrow('ipc is down')
        await flush()
        expect(unlistenChunk).toHaveBeenCalledTimes(1)
        expect(tauri.fetchStream).not.toHaveBeenCalled()

        controller.abort()
        expect(tauri.emit).not.toHaveBeenCalled()
    })

    it('ignores an abort that comes after the stream has finished', async () => {
        const stream = mockStream()
        const controller = new AbortController()
        const promise = fetchSSE(url, { signal: controller.signal, onMessage: vi.fn(), onError: vi.fn() })
        await flush()
        stream.finish()
        await promise

        controller.abort()

        expect(tauri.emit).not.toHaveBeenCalled()
    })
})
