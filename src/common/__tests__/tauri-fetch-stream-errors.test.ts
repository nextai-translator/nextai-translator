import { describe, expect, it, vi } from 'vitest'
import { Claude } from '../engines/claude'
import { fetchSSE } from '../utils'

const tauri = vi.hoisted(() => ({
    invoke: vi.fn(),
    listeners: new Map<string, (event: { payload: unknown }) => void>(),
}))

vi.mock('@tauri-apps/api/core', () => ({ invoke: tauri.invoke }))

vi.mock('@tauri-apps/api/event', () => ({
    emit: vi.fn(),
    listen: async (event: string, handler: (event: { payload: unknown }) => void) => {
        tauri.listeners.set(event, handler)
        return () => tauri.listeners.delete(event)
    },
}))

vi.stubGlobal('__TAURI__', {})

const CALL_ERROR = 'failed to call API: error sending request: error trying to connect'
const READ_ERROR = 'failed to read response chunk: request or response body error'
const TEXT = { type: 'content_block_delta', delta: { type: 'text_delta', text: '你好' } }

const sse = (event: object) => `data: ${JSON.stringify(event)}\n\n`

// One `fetch_stream` call as the renderer sees it: the events of a response, if one arrived, then the result.
function stubFetchStream({ chunks, error }: { chunks?: string[]; error?: string }) {
    tauri.invoke.mockImplementation(async (command: string, args: { id: string }) => {
        if (command === 'get_config_content') {
            return '{}'
        }
        if (command !== 'fetch_stream') {
            return
        }
        const send = (event: string, payload: object) =>
            tauri.listeners.get(event)?.({ payload: { id: args.id, status: 200, ...payload } })
        if (chunks) {
            send('fetch-stream-status-code', {})
            chunks.forEach((data) => send('fetch-stream-chunk', { data, done: false }))
            send('fetch-stream-chunk', { data: '', done: true })
        }
        if (error) {
            throw error
        }
        return ''
    })
}

function createMessageRequest() {
    return {
        rolePrompt: '',
        commandPrompt: 'Translate hello to Chinese',
        onMessage: vi.fn().mockResolvedValue(undefined),
        onError: vi.fn(),
        onFinished: vi.fn(),
        signal: new AbortController().signal,
    }
}

describe('a fetch_stream command that fails', () => {
    it('rejects fetchSSE with the Rust error and removes its listeners', async () => {
        stubFetchStream({ error: CALL_ERROR })

        await expect(fetchSSE('http://127.0.0.1:9', { onMessage: vi.fn(), onError: vi.fn() })).rejects.toBe(CALL_ERROR)

        expect(tauri.listeners.has('fetch-stream-status-code')).toBe(false)
        expect(tauri.listeners.has('fetch-stream-chunk')).toBe(false)
    })

    it('does not make Claude report a finish after a stream that broke off', async () => {
        stubFetchStream({ chunks: [sse(TEXT)], error: READ_ERROR })
        const req = createMessageRequest()

        await expect(new Claude().sendMessage(req)).rejects.toBe(READ_ERROR)

        expect(req.onMessage).toHaveBeenCalledWith({ content: '你好', role: '' })
        expect(req.onFinished).not.toHaveBeenCalled()
    })
})

describe('a fetch_stream command that succeeds', () => {
    it('makes Claude report the finish once', async () => {
        stubFetchStream({ chunks: [sse(TEXT), sse({ type: 'message_stop' })] })
        const req = createMessageRequest()

        await new Claude().sendMessage(req)

        expect(req.onMessage).toHaveBeenCalledWith({ content: '你好', role: '' })
        expect(req.onFinished).toHaveBeenCalledTimes(1)
        expect(req.onError).not.toHaveBeenCalled()
    })
})
