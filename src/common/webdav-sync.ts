import { isEqual } from 'underscore'
import { isRecord } from './settings-schema'
import {
    mergeSettings,
    type ConflictItem,
    type ConflictPreference,
    type SettingsChanges,
    type SettingsSnapshot,
    type SyncBaseline,
} from './webdav-merge'

export { webdavSettingKeys } from './webdav-merge'
export type { ConflictPreference, SettingsChanges, SettingsSnapshot, SyncBaseline } from './webdav-merge'

export interface WebDAVConnection {
    url: string
    username: string
    password: string
    passphrase: string
}

export interface ConflictResolution {
    preference: ConflictPreference
    snapshot: { salt: string; local: string; remote: string }
}

export class SyncConflict extends Error {
    constructor(
        readonly items: ConflictItem[],
        readonly snapshot: ConflictResolution['snapshot']
    ) {
        super('conflict')
    }
}

interface SyncOptions {
    connection: WebDAVConnection
    fetch: (url: string, init: RequestInit) => Promise<Response>
    readLocal: () => Promise<SettingsSnapshot>
    writeLocal: (settings: SettingsChanges) => Promise<void>
    baseline?: SyncBaseline
    resolution?: ConflictResolution
}

export class SyncError extends Error {
    constructor(
        readonly code: string,
        readonly status?: number
    ) {
        super(code)
    }
}

const FILE_VERSION = 1
const MAX_FILE_BYTES = 512 * 1024
const REQUEST_TIMEOUT_MS = 15000
const SETTINGS_DIRECTORY = 'nextai-translator/'
const SETTINGS_FILENAME = 'nextai-settings.json'
export const MIN_PASSPHRASE_LENGTH = 12

export function isSyncBaseline(value: unknown): value is SyncBaseline {
    return (
        isRecord(value) &&
        typeof value.salt === 'string' &&
        /^[A-Za-z0-9+/]{22}==$/.test(value.salt) &&
        isRecord(value.fingerprints) &&
        Object.values(value.fingerprints).every(
            (hash) => typeof hash === 'string' && /^[A-Za-z0-9+/]{43}=$/.test(hash)
        ) &&
        (value.actionOrder === undefined ||
            (Array.isArray(value.actionOrder) && value.actionOrder.every((id) => typeof id === 'string')))
    )
}

export function webdavURL(input: string): URL {
    let url: URL
    try {
        url = new URL(input.trim())
    } catch {
        throw new SyncError('url')
    }
    const loopback = ['localhost', '127.0.0.1', '[::1]'].includes(url.hostname)
    if (
        (url.protocol !== 'https:' && !(loopback && url.protocol === 'http:')) ||
        url.username ||
        url.password ||
        url.search ||
        url.hash
    ) {
        throw new SyncError('url')
    }
    // The earlier settings screen accepted a complete JSON file URL.
    if (!url.pathname.endsWith('/') && !/\.json$/i.test(url.pathname)) {
        url.pathname += '/'
    }
    return url
}

function canUpdateWithETag(etag: string | null, address: URL): boolean {
    if (!etag) {
        return false
    }
    if (/^"[\x21\x23-\x7e\x80-\xff]*"$/.test(etag)) {
        return true
    }
    // Nutstore sends an unquoted base64url tag and expects it verbatim in If-Match.
    return (
        address.origin === 'https://dav.jianguoyun.com' &&
        address.pathname.startsWith('/dav/') &&
        /^[A-Za-z0-9_-]{22}$/.test(etag)
    )
}

function base64(bytes: Uint8Array): string {
    return btoa(Array.from(bytes, (value) => String.fromCharCode(value)).join(''))
}

function fromBase64(value: string): Uint8Array {
    return Uint8Array.from(atob(value), (char) => char.charCodeAt(0))
}

async function deriveKey(passphrase: string, salt: Uint8Array) {
    const secret = await crypto.subtle.importKey('raw', new TextEncoder().encode(passphrase), 'PBKDF2', false, [
        'deriveKey',
    ])
    return crypto.subtle.deriveKey(
        { name: 'PBKDF2', hash: 'SHA-256', salt, iterations: 600000 },
        secret,
        { name: 'AES-GCM', length: 256 },
        false,
        ['encrypt', 'decrypt']
    )
}

async function createFingerprint(passphrase: string, salt: string) {
    const encoder = new TextEncoder()
    const secret = await crypto.subtle.importKey('raw', encoder.encode(passphrase), 'PBKDF2', false, ['deriveKey'])
    const key = await crypto.subtle.deriveKey(
        { name: 'PBKDF2', hash: 'SHA-256', salt: fromBase64(salt), iterations: 600000 },
        secret,
        { name: 'HMAC', hash: 'SHA-256', length: 256 },
        false,
        ['sign']
    )
    return async (value: unknown) => {
        const canonical = JSON.stringify(value, (_key, item: unknown) =>
            isRecord(item)
                ? Object.fromEntries(
                      Object.keys(item)
                          .sort()
                          .map((name) => [name, item[name]])
                  )
                : item
        )
        const digest = await crypto.subtle.sign('HMAC', key, encoder.encode(canonical))
        return base64(new Uint8Array(digest))
    }
}

export async function encryptSettings(settings: SettingsSnapshot, passphrase: string): Promise<string> {
    const salt = crypto.getRandomValues(new Uint8Array(16))
    const iv = crypto.getRandomValues(new Uint8Array(12))
    const key = await deriveKey(passphrase, salt)
    const ciphertext = await crypto.subtle.encrypt(
        { name: 'AES-GCM', iv },
        key,
        new TextEncoder().encode(JSON.stringify(settings))
    )
    return JSON.stringify({
        version: FILE_VERSION,
        salt: base64(salt),
        iv: base64(iv),
        data: base64(new Uint8Array(ciphertext)),
    })
}

async function decryptSettings(body: string, passphrase: string): Promise<SettingsSnapshot> {
    try {
        const file: unknown = JSON.parse(body)
        if (
            !isRecord(file) ||
            file.version !== FILE_VERSION ||
            typeof file.salt !== 'string' ||
            typeof file.iv !== 'string' ||
            typeof file.data !== 'string'
        ) {
            throw new Error()
        }
        const salt = fromBase64(file.salt)
        const iv = fromBase64(file.iv)
        if (salt.length !== 16 || iv.length !== 12) {
            throw new Error()
        }
        const key = await deriveKey(passphrase, salt)
        const plaintext = await crypto.subtle.decrypt({ name: 'AES-GCM', iv }, key, fromBase64(file.data))
        const settings: unknown = JSON.parse(new TextDecoder().decode(plaintext))
        if (!isRecord(settings)) {
            throw new Error()
        }
        return settings
    } catch {
        throw new SyncError('file')
    }
}

async function readFile(response: Response): Promise<string> {
    const reader = response.body?.getReader()
    if (!reader) {
        throw new SyncError('file')
    }
    const decoder = new TextDecoder()
    let size = 0
    let body = ''
    try {
        for (;;) {
            const { done, value } = await reader.read()
            if (done) {
                return body + decoder.decode()
            }
            size += value.byteLength
            if (size > MAX_FILE_BYTES) {
                throw new SyncError('size')
            }
            body += decoder.decode(value, { stream: true })
        }
    } finally {
        await reader.cancel().catch(() => undefined)
        reader.releaseLock()
    }
}

async function withResponse<T>(
    request: SyncOptions['fetch'],
    url: string,
    init: RequestInit,
    handle: (response: Response) => Promise<T>
): Promise<T> {
    const controller = new AbortController()
    const timer = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS)
    try {
        const response = await request(url, {
            ...init,
            signal: controller.signal,
            redirect: 'error',
            credentials: 'omit',
            cache: 'no-store',
        })
        try {
            return await handle(response)
        } finally {
            if (!response.bodyUsed) {
                await response.body?.cancel().catch(() => undefined)
            }
        }
    } catch (error) {
        if (error instanceof SyncError) {
            throw error
        }
        throw new SyncError(controller.signal.aborted ? 'timeout' : 'network')
    } finally {
        clearTimeout(timer)
    }
}

export function validateWebDAVConnection(connection: WebDAVConnection): URL {
    const address = webdavURL(connection.url)
    if ([...connection.passphrase.trim()].length < MIN_PASSPHRASE_LENGTH) {
        throw new SyncError('passphrase')
    }
    if (connection.username.includes(':') || (!connection.username && connection.password)) {
        throw new SyncError('credentials')
    }
    return address
}

export async function synchronizeSettings({
    connection,
    fetch,
    readLocal,
    writeLocal,
    baseline,
    resolution,
}: SyncOptions): Promise<SyncBaseline> {
    const address = validateWebDAVConnection(connection)
    const collection = address.pathname.endsWith('/') ? new URL(SETTINGS_DIRECTORY, address).href : undefined
    const url = collection ? new URL(SETTINGS_FILENAME, collection).href : address.href
    const headers: Record<string, string> = {}
    if (connection.username) {
        headers.Authorization =
            'Basic ' + base64(new TextEncoder().encode(connection.username + ':' + connection.password))
    }
    const local = await readLocal()
    const { remote, etag } = await withResponse(fetch, url, { headers }, async (response) => {
        // Nutstore returns 409 when the app's folder has not been created yet.
        if (response.status === 404 || response.status === 410 || (collection && response.status === 409)) {
            return { remote: undefined, etag: null }
        }
        if (response.status === 409) {
            throw new SyncError('missing-folder', 409)
        }
        if (response.status === 401) {
            throw new SyncError('unauthorized', 401)
        }
        if (response.status !== 200) {
            throw new SyncError('http', response.status)
        }
        return {
            remote: await decryptSettings(await readFile(response), connection.passphrase),
            etag: response.headers.get('ETag'),
        }
    })
    const salt = baseline?.salt ?? resolution?.snapshot.salt ?? base64(crypto.getRandomValues(new Uint8Array(16)))
    const fingerprint = await createFingerprint(connection.passphrase, salt)
    const snapshot = {
        salt,
        local: await fingerprint(local),
        remote: await fingerprint({ remote, etag }),
    }
    if (resolution && !isEqual(resolution.snapshot, snapshot)) {
        throw new SyncError('conflict-changed')
    }
    const { merged, changes, conflicts, fingerprints, actionOrder } = await mergeSettings({
        local,
        remote: remote ?? {},
        fingerprint,
        baseline,
        preference: resolution?.preference,
    })
    if (conflicts.length && !resolution) {
        throw new SyncConflict(conflicts, snapshot)
    }

    if (!isEqual(local, await readLocal())) {
        throw new SyncError('local-changed')
    }
    if (!isEqual(remote, merged)) {
        // An existing file may only be replaced with an exact version match.
        if (remote && !canUpdateWithETag(etag, address)) {
            throw new SyncError('etag')
        }
        const body = await encryptSettings(merged, connection.passphrase)
        if (body.length > MAX_FILE_BYTES) {
            throw new SyncError('size')
        }
        const upload = () =>
            withResponse(
                fetch,
                url,
                {
                    method: 'PUT',
                    headers: {
                        ...headers,
                        'Content-Type': 'application/json',
                        ...(etag ? { 'If-Match': etag } : { 'If-None-Match': '*' }),
                    },
                    body,
                },
                async (response) => response.status
            )
        let status = await upload()
        if (!remote && collection && (status === 404 || status === 409)) {
            const created = await withResponse(
                fetch,
                collection,
                { method: 'MKCOL', headers },
                async (response) => response.status
            )
            if (created === 401) {
                throw new SyncError('unauthorized', created)
            }
            // A concurrent client may already have created the collection.
            if (created !== 201 && created !== 200 && created !== 204 && created !== 405) {
                if (created === 404 || created === 409) {
                    throw new SyncError('missing-folder', created)
                }
                throw new SyncError('create-folder', created)
            }
            status = await upload()
        }
        if (status === 401) {
            throw new SyncError('unauthorized', status)
        }
        if (status === 409 || (collection && status === 404)) {
            throw new SyncError('missing-folder', status)
        }
        if (status === 412) {
            throw new SyncError('remote-changed', status)
        }
        if (![200, 201, 204].includes(status)) {
            throw new SyncError('http', status)
        }
    }
    if (Object.keys(changes).length) {
        if (!isEqual(local, await readLocal())) {
            throw new SyncError('local-changed')
        }
        await writeLocal(changes)
    }
    return { salt, fingerprints, actionOrder }
}
