import { webcrypto } from 'node:crypto'
import { beforeAll, describe, expect, it, vi } from 'vitest'
import { defaultActionSettings, isSyncedAction, type ActionSettingsSnapshot } from './webdav-action-settings'
import {
    encryptSettings,
    SettingsChanges,
    SettingsSnapshot,
    SyncBaseline,
    SyncConflict,
    synchronizeSettings,
    webdavURL,
} from './webdav-sync'

beforeAll(() => {
    vi.stubGlobal('crypto', webcrypto)
})

const connection = {
    url: 'https://dav.example.com/config.json',
    username: 'alice',
    password: 'dav-password',
    passphrase: 'sync passphrase',
}

function expectBasicAuth(headers: Headers) {
    const authorization = headers.get('Authorization') ?? ''
    expect(authorization).toMatch(/^Basic [A-Za-z0-9+/=]+$/)
    expect(atob(authorization.slice('Basic '.length))).toBe(`${connection.username}:${connection.password}`)
}

function createServer(formatETag = (revision: number) => `"${revision}"`) {
    let body: string | undefined
    let revision = 0
    let sendETag = true
    let rejectedStatus: number | undefined
    let rejectGet = false
    const fetch = vi.fn(async (_url: string, options: RequestInit) => {
        const headers = new Headers(options.headers)
        if (options.method !== 'PUT') {
            if (rejectGet) return new Response(null, { status: 401 })
            return body
                ? new Response(body, { headers: sendETag ? { ETag: formatETag(revision) } : {} })
                : new Response(null, { status: 404 })
        }
        const validCondition = body
            ? headers.get('If-Match') === formatETag(revision)
            : headers.get('If-None-Match') === '*'
        if (!validCondition || rejectedStatus) {
            return new Response(null, { status: rejectedStatus ?? 412 })
        }
        body = options.body as string
        revision++
        return new Response(null, { status: 204 })
    })
    return {
        fetch,
        get body() {
            return body
        },
        replace: async (settings: SettingsSnapshot, passphrase = connection.passphrase) => {
            body = await encryptSettings(settings, passphrase)
            revision++
        },
        omitETag: () => {
            sendETag = false
        },
        rejectWrites: (status = 412) => {
            rejectedStatus = status
        },
        rejectReads: () => {
            rejectGet = true
        },
    }
}

function device(server: ReturnType<typeof createServer>, initial: SettingsSnapshot = {}) {
    const local = { ...initial }
    let baseline: SyncBaseline | undefined
    const writeLocal = vi.fn(async ({ actionChanges, ...changes }: SettingsChanges) => {
        Object.assign(local, changes)
        if (actionChanges) {
            const existing = local.actionSettings as ActionSettingsSnapshot
            local.actionSettings = {
                actions: actionChanges.actions,
                defaultAction:
                    actionChanges.defaultAction === undefined ? existing.defaultAction : actionChanges.defaultAction,
            }
        }
    })
    return {
        local,
        writeLocal,
        sync: async (options: Partial<Parameters<typeof synchronizeSettings>[0]> = {}) => {
            baseline = await synchronizeSettings({
                connection,
                fetch: server.fetch,
                readLocal: async () => ({ ...local }),
                writeLocal,
                baseline,
                ...options,
            })
            return baseline
        },
    }
}

function withActions(...actions: typeof defaultActionSettings.actions): SettingsSnapshot {
    return { actionSettings: { ...defaultActionSettings, actions: [...defaultActionSettings.actions, ...actions] } }
}

async function getConflict(sync: Promise<unknown>): Promise<SyncConflict> {
    const result = await sync.catch((error: unknown) => error)
    expect(result).toBeInstanceOf(SyncConflict)
    return result as SyncConflict
}

async function decryptUploaded(server: ReturnType<typeof createServer>) {
    const file = JSON.parse(server.body!)
    const secret = await webcrypto.subtle.importKey('raw', Buffer.from(connection.passphrase), 'PBKDF2', false, [
        'deriveKey',
    ])
    const key = await webcrypto.subtle.deriveKey(
        { name: 'PBKDF2', hash: 'SHA-256', salt: Buffer.from(file.salt, 'base64'), iterations: 600000 },
        secret,
        { name: 'AES-GCM', length: 256 },
        false,
        ['decrypt']
    )
    const raw = await webcrypto.subtle.decrypt(
        { name: 'AES-GCM', iv: Buffer.from(file.iv, 'base64') },
        key,
        Buffer.from(file.data, 'base64')
    )
    return JSON.parse(Buffer.from(raw).toString())
}

describe('WebDAV settings sync', () => {
    it('encrypts the complete snapshot and restores false, zero, empty and nested values on another device', async () => {
        const server = createServer()
        const settings = {
            apiKeys: 'test-api-key-汉字',
            automaticCheckForUpdates: false,
            uiFontSize: 0,
            geminiAPIURL: '',
            actionSettings: {
                actions: [
                    ...defaultActionSettings.actions,
                    { syncId: 'custom:device:1', name: 'Custom', provider: 'OpenAI', apiModel: 'model' },
                ],
                defaultAction: 'custom:device:1',
            },
        }
        const baseline = await device(server, settings).sync()
        expect(JSON.stringify(baseline)).not.toMatch(/test-api-key|"Custom"|sync passphrase/)
        expect(baseline?.fingerprints.apiKeys).toMatch(/^[\w+/]{43}=$/)
        expect(server.body).not.toMatch(/test-api-key|dav-password|sync passphrase|apiKeys|actionSettings/)
        expectBasicAuth(new Headers(server.fetch.mock.calls[0][1].headers))
        const second = device(server, withActions())
        await second.sync()
        expect(second.local).toEqual(settings)
        expect(server.fetch.mock.calls.filter(([, request]) => request.method === 'PUT')).toHaveLength(1)
    })

    it('merges edits to different keys and propagates a cleared value', async () => {
        const server = createServer()
        const first = device(server, { fontSize: 15, apiKeys: 'test-key' })
        const second = device(server)
        await first.sync()
        await second.sync()
        delete first.local.apiKeys
        second.local.fontSize = 18
        await first.sync()
        await second.sync()
        expect(second.local).toEqual({ fontSize: 18, apiKeys: null })
        await first.sync()
        expect(first.local).toEqual({ fontSize: 18 })
    })

    it('requires an explicit choice for overlapping edits and preserves unrelated changes', async () => {
        const server = createServer()
        const first = device(server, { fontSize: 15 })
        const second = device(server)
        await first.sync()
        await second.sync()
        first.local.fontSize = 16
        second.local.fontSize = 18
        second.local.autoCollect = false
        await first.sync()
        const savedFile = server.body
        const conflict = await getConflict(second.sync())
        expect(conflict.items).toEqual([{ key: 'fontSize' }])
        expect(server.body).toBe(savedFile)
        expect(second.local.fontSize).toBe(18)
        await second.sync({ resolution: { preference: 'remote', snapshot: conflict.snapshot } })
        expect(second.local).toEqual({ fontSize: 16, autoCollect: false })
        await first.sync()
        expect(first.local.autoCollect).toBe(false)
    })

    it('preserves newer values, skips invalid local and remote keys, and still synchronizes the rest', async () => {
        const server = createServer()
        const future = {
            provider: 'FutureProvider',
            futureField: { keep: true },
            actionSettings: {
                actions: [{ syncId: 'mode:new-action', name: 'Future action' }],
                defaultAction: 'mode:new-action',
            },
            fontSize: 22,
        }
        await server.replace(future)
        const first = device(server, { provider: 'OpenAI', apiKeys: 'valid', uiFontSize: 'invalid' })
        await first.sync()
        expect(first.local).toEqual({ provider: 'OpenAI', apiKeys: 'valid', uiFontSize: 'invalid', fontSize: 22 })
        const second = device(server, { provider: 'Gemini' })
        await second.sync()
        expect(second.local).toEqual({ provider: 'Gemini', apiKeys: 'valid', fontSize: 22 })
        // The older clients never replace the unknown provider while writing their other settings.
        const updated = await decryptUploaded(server)
        expect(updated).toEqual({ ...future, apiKeys: 'valid' })
    })

    it('merges supported actions while preserving a future provider, modes and metadata', async () => {
        const server = createServer()
        const futureProvider = { syncId: 'custom:future', name: 'Future provider', provider: 'FutureProvider' }
        const futureBuiltin = { syncId: 'mode:future', mode: 'future', name: 'Future mode' }
        const futureMetadata = { syncId: 'custom:metadata', name: 'Future metadata', config: { nested: true } }
        const localVersion = {
            syncId: futureProvider.syncId,
            name: 'Locally supported version',
            provider: 'OpenAI' as const,
        }
        const newLocal = { syncId: 'custom:new-local', name: 'New local action' }
        const newRemote = { syncId: 'custom:new-remote', name: 'New remote action' }
        const [translate] = defaultActionSettings.actions
        await server.replace({
            actionSettings: {
                actions: [translate, futureProvider, newRemote, futureBuiltin, futureMetadata],
                defaultAction: futureProvider.syncId,
                metadataVersion: 2,
            },
        })
        const client = device(server, withActions(localVersion, newLocal))
        await client.sync()
        const remote = (await decryptUploaded(server)).actionSettings
        expect(remote.defaultAction).toBe(futureProvider.syncId)
        expect(remote.metadataVersion).toBe(2)
        expect(remote.actions).toEqual(
            expect.arrayContaining([
                futureProvider,
                futureBuiltin,
                futureMetadata,
                newLocal,
                newRemote,
                ...defaultActionSettings.actions,
            ])
        )
        expect(remote.actions.filter(({ syncId }: { syncId: string }) => syncId === futureProvider.syncId)).toEqual([
            futureProvider,
        ])

        const applied = client.local.actionSettings as ActionSettingsSnapshot
        expect(applied.defaultAction).toBe(defaultActionSettings.defaultAction)
        expect(applied.actions).toEqual(expect.arrayContaining([localVersion, newLocal, newRemote]))
        expect(applied.actions).not.toEqual(expect.arrayContaining([futureBuiltin]))
        expect(applied.actions).not.toEqual(expect.arrayContaining([futureProvider]))
        expect(applied.actions).not.toEqual(expect.arrayContaining([futureMetadata]))
        const writes = server.fetch.mock.calls.filter(([, options]) => options.method === 'PUT').length
        await client.sync()
        expect(server.fetch.mock.calls.filter(([, options]) => options.method === 'PUT')).toHaveLength(writes)
    })

    it('does not upload an unsupported local record or delete it while applying another action', async () => {
        const server = createServer()
        const invalid = { syncId: 'custom:opaque-local', name: 'Opaque local record', provider: 'FutureProvider' }
        const other = { syncId: 'custom:remote', name: 'Remote action' }
        await server.replace(withActions(other))
        const client = device(server, {
            actionSettings: { ...defaultActionSettings, actions: [...defaultActionSettings.actions, invalid] },
        })
        await client.sync()
        expect(client.writeLocal).toHaveBeenCalledWith({
            actionChanges: expect.objectContaining({
                actions: [...defaultActionSettings.actions, other],
                expected: [...defaultActionSettings.actions, invalid],
                deletedIds: [],
            }),
        })
        expect((await decryptUploaded(server)).actionSettings).toEqual(withActions(other).actionSettings)
    })

    it('keeps device settings local and removes them from files uploaded by the earlier implementation', async () => {
        const server = createServer()
        const local = { hotkey: 'Command+T', runAtStartup: false, ollamaAPIURL: 'http://localhost:11434' }
        await server.replace({
            fontSize: 18,
            proxy: { server: 'localhost', basicAuth: { password: 'old' } },
            hotkey: 'Alt+T',
            runAtStartup: true,
            ollamaAPIURL: 'http://localhost:8000',
        })
        const first = device(server, local)
        await first.sync()
        expect(first.local).toEqual({ ...local, fontSize: 18 })
        expect(await decryptUploaded(server)).toEqual({ fontSize: 18 })
    })

    it('rejects an incorrect or short passphrase without writing', async () => {
        const server = createServer()
        const first = device(server, { fontSize: 15 })
        await expect(first.sync({ connection: { ...connection, passphrase: 'short' } })).rejects.toMatchObject({
            code: 'passphrase',
        })
        expect(server.fetch).not.toHaveBeenCalled()
        await server.replace({ fontSize: 18 }, 'another passphrase')
        await expect(first.sync()).rejects.toMatchObject({ code: 'file' })
        expect(first.writeLocal).not.toHaveBeenCalled()
        expect(server.fetch).toHaveBeenCalledTimes(1)
    })

    it('reports missing folders and wrong credentials independently', async () => {
        const server = createServer()
        const first = device(server, { fontSize: 15 })
        server.rejectWrites(409)
        await expect(first.sync()).rejects.toMatchObject({ code: 'missing-folder', status: 409 })
        server.rejectWrites(401)
        await expect(first.sync()).rejects.toMatchObject({ code: 'unauthorized', status: 401 })
        server.rejectReads()
        await expect(first.sync()).rejects.toMatchObject({ code: 'unauthorized', status: 401 })
        expect(first.writeLocal).not.toHaveBeenCalled()
    })

    it('combines independent actions on the first sync and propagates confirmed deletions', async () => {
        const server = createServer()
        const actionA = { syncId: 'custom:a', name: 'Action A' }
        const actionB = { syncId: 'custom:b', name: 'Action B' }
        const first = device(server, withActions(actionA))
        const second = device(server, withActions(actionB))
        await first.sync()
        await second.sync()
        expect(second.local).toEqual(withActions(actionA, actionB))
        await first.sync()
        first.local.actionSettings = withActions(actionB).actionSettings
        second.local.actionSettings = withActions(actionA, { ...actionB, name: 'Action B edited' }).actionSettings
        await first.sync()
        await second.sync()
        expect(second.local).toEqual(withActions({ ...actionB, name: 'Action B edited' }))
    })

    it('requests confirmation when two existing values differ on the first sync', async () => {
        const server = createServer()
        await server.replace({ fontSize: 19, apiKeys: 'remote-key' })
        const first = device(server, { fontSize: 16, autoTranslate: true })
        const conflict = await getConflict(first.sync())
        expect(conflict.items).toEqual([{ key: 'fontSize' }])
        expect(first.writeLocal).not.toHaveBeenCalled()
        await first.sync({ resolution: { preference: 'local', snapshot: conflict.snapshot } })
        expect(first.local).toEqual({ fontSize: 16, autoTranslate: true, apiKeys: 'remote-key' })
    })

    it('lists conflicting actions and does not replay a decision against changed settings', async () => {
        const server = createServer()
        const action = { syncId: 'custom:shared', name: 'Original' }
        const first = device(server, withActions(action))
        const second = device(server, withActions())
        await first.sync()
        await second.sync()
        first.local.actionSettings = withActions({ ...action, name: 'Remote edit' }).actionSettings
        second.local.actionSettings = withActions({ ...action, name: 'Local edit' }).actionSettings
        await first.sync()
        const conflict = await getConflict(second.sync())
        expect(conflict.items).toEqual([{ key: 'action:custom:shared', action: 'Local edit' }])
        first.local.fontSize = 30
        await first.sync()
        await expect(
            second.sync({ resolution: { preference: 'remote', snapshot: conflict.snapshot } })
        ).rejects.toMatchObject({ code: 'conflict-changed' })
        const updated = await getConflict(second.sync())
        await second.sync({ resolution: { preference: 'local', snapshot: updated.snapshot } })
        expect(second.local).toEqual({ ...withActions({ ...action, name: 'Local edit' }), fontSize: 30 })
    })

    const nutstore = { ...connection, url: 'https://dav.jianguoyun.com/dav/' }
    const nutstoreTag = '-test_Tag-0123456789AB'

    it('passes the Nutstore version token verbatim in If-Match', async () => {
        const server = createServer(() => nutstoreTag)
        const client = device(server, { fontSize: 17 })
        await client.sync({ connection: nutstore })
        client.local.fontSize = 23
        await client.sync({ connection: nutstore })
        const [url, update] = server.fetch.mock.calls[server.fetch.mock.calls.length - 1]
        expect(url).toBe('https://dav.jianguoyun.com/dav/nextai-translator/nextai-settings.json')
        expect(new Headers(update.headers).get('If-Match')).toBe(nutstoreTag)
        expect(await decryptUploaded(server)).toEqual({ fontSize: 23 })
    })

    it.each([
        ['another WebDAV host', connection, nutstoreTag],
        ['another path on the Nutstore host', { ...nutstore, url: 'https://dav.jianguoyun.com/other/' }, nutstoreTag],
        ['a weak Nutstore tag', nutstore, 'W/"' + nutstoreTag + '"'],
        ['a wildcard', nutstore, '*'],
        ['a list of tags', nutstore, '"' + nutstoreTag + '", "unexpected"'],
    ])('refuses to update with %s', async (_case, target, etag) => {
        const server = createServer(() => etag)
        const client = device(server, { fontSize: 17 })
        await client.sync({ connection: target })
        client.local.fontSize = 23
        await expect(client.sync({ connection: target })).rejects.toMatchObject({ code: 'etag' })
        expect(server.fetch.mock.calls.filter(([, request]) => request.method === 'PUT')).toHaveLength(1)
    })

    it('requires a strong ETag for updates and rejects a concurrent remote write', async () => {
        const server = createServer()
        const first = device(server, { fontSize: 15 })
        await first.sync()
        first.local.fontSize = 18
        server.omitETag()
        await expect(first.sync()).rejects.toMatchObject({ code: 'etag' })
        const nextServer = createServer()
        await nextServer.replace({ autoTranslate: false })
        const second = device(nextServer, { fontSize: 15 })
        nextServer.rejectWrites()
        await expect(second.sync()).rejects.toMatchObject({ code: 'remote-changed' })
        expect(second.writeLocal).not.toHaveBeenCalled()
    })

    it('rejects a local edit during sync before applying the remote settings', async () => {
        const server = createServer()
        await server.replace({ fontSize: 18 })
        const first = device(server)
        const readLocal = vi.fn().mockResolvedValueOnce({}).mockResolvedValue({ fontSize: 21 })
        await expect(first.sync({ readLocal })).rejects.toMatchObject({ code: 'local-changed' })
        expect(first.writeLocal).not.toHaveBeenCalled()
    })

    it('creates the app folder and file from a directory URL on servers that return 409', async () => {
        const server = createServer()
        const directory = 'https://dav.example.com/dav/nextai-translator/'
        const file = directory + 'nextai-settings.json'
        const requests: [string, string, string | null][] = []
        let directoryExists = false
        const client = device(server, { fontSize: 15 })
        const folderConnection = { ...connection, url: 'https://dav.example.com/dav/' }

        const fetch = async (url: string, options: RequestInit) => {
            const method = options.method ?? 'GET'
            const headers = new Headers(options.headers)
            requests.push([method, url, headers.get('If-Match') ?? headers.get('If-None-Match')])
            if (method === 'MKCOL') {
                expectBasicAuth(headers)
                directoryExists = true
                return new Response(null, { status: 201 })
            }
            if (!directoryExists) return new Response(null, { status: 409 })
            return server.fetch(url, options)
        }

        await client.sync({ connection: folderConnection, fetch })
        client.local.fontSize = 18
        await client.sync({ connection: folderConnection, fetch })
        expect(requests).toEqual([
            ['GET', file, null],
            ['PUT', file, '*'],
            ['MKCOL', directory, null],
            ['PUT', file, '*'],
            ['GET', file, null],
            ['PUT', file, '"1"'],
        ])
        expect(await decryptUploaded(server)).toEqual({ fontSize: 18 })
    })

    it.each([404, 409])('reports a missing base directory when MKCOL returns %i', async (status) => {
        const server = createServer()
        const client = device(server, { fontSize: 15 })
        const fetch = vi.fn(
            async (_url: string, options: RequestInit) =>
                new Response(null, { status: options.method === 'MKCOL' ? status : 409 })
        )
        await expect(
            client.sync({
                connection: { ...connection, url: 'https://dav.example.com/missing/' },
                fetch,
            })
        ).rejects.toMatchObject({ code: 'missing-folder', status })
        expect(fetch.mock.calls.map(([, options]) => options.method ?? 'GET')).toEqual(['GET', 'PUT', 'MKCOL'])
    })

    it('retains the create precondition after a concurrent client creates the folder', async () => {
        const server = createServer()
        const client = device(server, { fontSize: 15 })
        let createdElsewhere = false
        const fetch = vi.fn(async (_url: string, options: RequestInit) => {
            if (options.method === 'MKCOL') {
                createdElsewhere = true
                return new Response(null, { status: 405 })
            }
            if (options.method === 'PUT') {
                expect(new Headers(options.headers).get('If-None-Match')).toBe('*')
            }
            return new Response(null, { status: createdElsewhere ? 412 : 409 })
        })
        await expect(
            client.sync({
                connection: { ...connection, url: 'https://dav.example.com/dav/' },
                fetch,
            })
        ).rejects.toMatchObject({ code: 'remote-changed' })
        expect(fetch.mock.calls.map(([, options]) => options.method ?? 'GET')).toEqual(['GET', 'PUT', 'MKCOL', 'PUT'])
    })

    it('requires HTTPS except on the local machine and rejects credentials embedded in URLs', () => {
        expect(webdavURL('http://127.0.0.1:8080/local.json').port).toBe('8080')
        expect(webdavURL('http://[::1]:8080/local.json').hostname).toBe('[::1]')
        expect(webdavURL('https://dav.example.com/dav').pathname).toBe('/dav/')
        expect(webdavURL('https://dav.example.com/dav/archive.json/').pathname).toBe('/dav/archive.json/')
        expect(webdavURL('https://dav.example.com/dav/old.json').pathname).toBe('/dav/old.json')
        for (const url of [
            'http://dav.example.com/file.json',
            'https://user:pass@dav.example.com/file.json',
            'https://dav.example.com/dav/?token=secret',
        ]) {
            expect(() => webdavURL(url)).toThrow('url')
        }
    })

    it('syncs extended and dynamically discovered thinkingLevel values while rejecting invalid formats', async () => {
        const server = createServer()
        const dynamicAction = {
            syncId: 'custom:claude-dynamic',
            name: 'Claude Dynamic',
            provider: 'Claude' as const,
            apiModel: 'claude-opus-5-5',
            thinking: true,
            thinkingLevel: 'ultra',
        }
        const first = device(server, {
            ...withActions(dynamicAction),
            claudeThinking: true,
            claudeThinkingLevel: 'xhigh',
            thinkingEnabled: true,
            geminiThinkingLevel: 'xhigh',
        })
        const second = device(server, withActions())
        await first.sync()
        await second.sync()

        expect(second.local.claudeThinkingLevel).toBe('xhigh')
        expect(second.local.geminiThinkingLevel).toBe('xhigh')
        expect((second.local.actionSettings as ActionSettingsSnapshot).actions).toContainEqual(dynamicAction)
        expect(isSyncedAction({ ...dynamicAction, thinkingLevel: 'max' })).toBe(true)
        expect(isSyncedAction({ ...dynamicAction, thinkingLevel: 'INVALID' })).toBe(false)
        expect(isSyncedAction({ ...dynamicAction, thinkingLevel: 'has space' })).toBe(false)
    })
})
