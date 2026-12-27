/* eslint-disable @typescript-eslint/no-unused-vars */
/* eslint-disable @typescript-eslint/no-explicit-any */
import { createAbortError, throwIfAborted } from '../abort'
import { IBrowser } from '../types'

class BrowserStorageSync {
    async get(keys: string[]): Promise<Record<string, any>> {
        const result: Record<string, any> = {}
        for (const key of keys) {
            result[key] = await GM.getValue(key, null)
        }
        return result
    }

    async set(items: Record<string, any>): Promise<void> {
        Object.entries(items).forEach(async ([key, value]) => {
            value && (await GM.setValue(key, value))
        })
    }
}

class BrowserStorage {
    sync: BrowserStorageSync

    constructor() {
        this.sync = new BrowserStorageSync()
    }
}

class BrowserRuntimeOnMessage {
    // eslint-disable-next-line @typescript-eslint/no-empty-function
    addListener(_callback: (message: any, sender: any, sendResponse: any) => void): void {}
    // eslint-disable-next-line @typescript-eslint/no-empty-function
    removeListener(_callback: (message: any, sender: any, sendResponse: any) => void): void {}
}

class BrowserRuntime {
    onMessage: BrowserRuntimeOnMessage

    constructor() {
        this.onMessage = new BrowserRuntimeOnMessage()
    }

    // eslint-disable-next-line @typescript-eslint/no-empty-function
    sendMessage(_message: any): void {}

    getURL(path: string): string {
        return GM_getResourceURL(path)
    }
}

class BrowserI18n {
    detectLanguage(_text: string): Promise<{ languages: { language: string; percentage: number }[] }> {
        return new Promise((resolve) => {
            resolve({
                languages: [],
            })
        })
    }
}

class Browser implements IBrowser {
    storage: BrowserStorage
    runtime: BrowserRuntime
    i18n: BrowserI18n

    constructor() {
        this.storage = new BrowserStorage()
        this.runtime = new BrowserRuntime()
        this.i18n = new BrowserI18n()
    }
}

export const userscriptBrowser = new Browser()

async function getStreamText(stream: ReadableStream) {
    const reader = stream.getReader()
    const decoder = new TextDecoder()
    let str = ''
    for (;;) {
        const { value, done } = await reader.read()
        if (done) {
            break
        }
        str += decoder.decode(value, { stream: true })
    }
    reader.releaseLock()
    return str + decoder.decode()
}

export async function userscriptFetch(url: string, { body, headers, method, signal }: RequestInit): Promise<Response> {
    throwIfAborted(signal)
    // eslint-disable-next-line camelcase
    const isSupportStreaming = (GM_xmlhttpRequest as any)?.RESPONSE_TYPE_STREAM === 'stream' ? true : false
    return new Promise((resolve, reject) => {
        const handle = GM_xmlhttpRequest({
            url,
            data: body as string,
            headers: headers as any,
            method: method as any,
            responseType: (isSupportStreaming ? 'stream' : 'text') as any,
            onreadystatechange: async (r) => {
                Object.assign(r, { status: r.status })
                const ok = r.status >= 200 && r.status < 300
                if (isSupportStreaming) {
                    if (r.readyState === XMLHttpRequest.HEADERS_RECEIVED) {
                        resolve({
                            ...r,
                            ok,
                            body: r.response,
                            json: async () => JSON.parse(await getStreamText(r.response)),
                            text: async () => await getStreamText(r.response),
                        } as any as Response)
                    }
                } else {
                    if (r.readyState === XMLHttpRequest.DONE) {
                        resolve({
                            ...r,
                            ok,
                            body: new ReadableStream({
                                start(controller) {
                                    const str = new TextEncoder().encode(r.response)
                                    controller.enqueue(str)
                                },
                            }),
                            text: async () => r.response,
                            json: async () => JSON.parse(r.response),
                        } as any as Response)
                    }
                }
            },
        })
        signal?.addEventListener('abort', () => {
            handle.abort()
            reject(createAbortError())
        })
    })
}
