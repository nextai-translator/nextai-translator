/* eslint-disable camelcase */
import { describe, expect, it } from 'vitest'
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
