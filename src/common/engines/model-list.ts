type ModelListResponse = Pick<Response, 'ok' | 'status' | 'statusText' | 'json'>

// Reads an OpenAI-style `{ data: [...] }` model list. A rejected key or a
// server that does not implement the endpoint gets the server's own message
// instead of a TypeError from reading `data` on the error body.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export async function readModelList(resp: ModelListResponse): Promise<any[]> {
    const body = await resp.json().catch(() => undefined)
    if (resp.ok && !body?.error && Array.isArray(body?.data)) {
        return body.data
    }
    const error = body?.error
    const message = typeof error === 'string' ? error : error?.message ?? body?.message
    throw new Error(
        message || `Could not load the model list (HTTP ${resp.status}${resp.statusText ? ` ${resp.statusText}` : ''})`
    )
}
