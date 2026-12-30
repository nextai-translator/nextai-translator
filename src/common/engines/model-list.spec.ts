import { describe, expect, it } from 'vitest'
import { readModelList } from './model-list'

const response = (status: number, body: unknown, statusText = '') => ({
    ok: status >= 200 && status < 300,
    status,
    statusText,
    json: async () => {
        if (body === undefined) throw new SyntaxError('Unexpected end of JSON input')
        return body
    },
})

describe('readModelList', () => {
    it('returns the models', async () => {
        await expect(readModelList(response(200, { data: [{ id: 'gpt-4o' }] }))).resolves.toEqual([{ id: 'gpt-4o' }])
    })

    it("reports the server's error message", async () => {
        const body = { error: { message: 'Incorrect API key provided', type: 'invalid_request_error' } }
        await expect(readModelList(response(401, body))).rejects.toThrow('Incorrect API key provided')
    })

    it('does not treat a gateway error with a data array as a valid model list', async () => {
        await expect(readModelList(response(200, { error: { message: 'Key expired' }, data: [] }))).rejects.toThrow(
            'Key expired'
        )
        await expect(readModelList(response(200, { error: null, data: [] }))).resolves.toEqual([])
    })

    it('accepts a plain string error', async () => {
        await expect(readModelList(response(403, { error: 'Forbidden' }))).rejects.toThrow('Forbidden')
    })

    it('falls back to the HTTP status when the body has no message', async () => {
        await expect(readModelList(response(404, undefined, 'Not Found'))).rejects.toThrow(
            'Could not load the model list (HTTP 404 Not Found)'
        )
    })

    it('rejects a successful response without a list', async () => {
        await expect(readModelList(response(200, { models: [] }))).rejects.toThrow('HTTP 200')
    })
})
