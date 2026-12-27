import { afterEach, describe, expect, it, vi } from 'vitest'
import { readModelList } from '../engines/model-list'
import { userscriptFetch } from './userscript'

const url = 'https://api.example.com/v1/models'
const models = [{ id: 'gpt-4o' }, { id: 'gpt-4o-mini' }]

function stubStreaming(status: number, statusText: string, chunks: string[]) {
    const request = ({ onreadystatechange }: { onreadystatechange: (r: unknown) => void }) => {
        const response = new ReadableStream({
            start(controller) {
                chunks.forEach((chunk) => controller.enqueue(new TextEncoder().encode(chunk)))
                controller.close()
            },
        })
        onreadystatechange({ readyState: 2, status, statusText, response })
        return { abort: vi.fn() }
    }
    vi.stubGlobal('GM_xmlhttpRequest', Object.assign(request, { RESPONSE_TYPE_STREAM: 'stream' }))
}

function stubText(status: number, statusText: string, response: string) {
    vi.stubGlobal('GM_xmlhttpRequest', ({ onreadystatechange }: { onreadystatechange: (r: unknown) => void }) => {
        onreadystatechange({ readyState: 4, status, statusText, response })
        return { abort: vi.fn() }
    })
}

describe('userscriptFetch', () => {
    afterEach(() => {
        vi.unstubAllGlobals()
    })

    it('loads a model list from a streamed response', async () => {
        stubStreaming(200, 'OK', [JSON.stringify({ data: models })])
        await expect(readModelList(await userscriptFetch(url, {}))).resolves.toEqual(models)
    })

    it('reads a streamed body that arrives in several chunks', async () => {
        const body = JSON.stringify({ data: models })
        stubStreaming(200, 'OK', [body.slice(0, 20), body.slice(20)])
        await expect(readModelList(await userscriptFetch(url, {}))).resolves.toEqual(models)
    })

    it('loads a model list without streaming support', async () => {
        stubText(200, 'OK', JSON.stringify({ data: models }))
        await expect(readModelList(await userscriptFetch(url, {}))).resolves.toEqual(models)
    })

    it('falls back to the HTTP status when the error body is not JSON', async () => {
        const message = 'Could not load the model list (HTTP 404 Not Found)'
        stubStreaming(404, 'Not Found', ['not found'])
        await expect(readModelList(await userscriptFetch(url, {}))).rejects.toThrow(message)
        stubText(404, 'Not Found', 'not found')
        await expect(readModelList(await userscriptFetch(url, {}))).rejects.toThrow(message)
    })
})
