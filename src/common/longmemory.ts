// Opt-in LongMemory bridge. `longmemory` is an optional dependency and is only
// imported when a caller actually constructs a client, so the default path stays
// untouched and no native module is loaded for users who never enable it.

const DEFAULT_TIMEOUT_MS = 10_000

type LongMemoryModule = typeof import('longmemory')
type MemoryHandle = Awaited<ReturnType<LongMemoryModule['createMemory']>>
type CreateMemoryParams = Parameters<LongMemoryModule['createMemory']>[0]
type IngestResult = Awaited<ReturnType<MemoryHandle['ingest']>>
type RecallResult = Awaited<ReturnType<MemoryHandle['recall']>>

/** Only `strict` is verified in the published package. */
export type LongMemoryRecallMode = 'strict'

export interface LongMemoryClientOptions {
    /** Scope applied to every ingest and recall call made by this client. */
    userId: string
    /** Isolates this client's memory from other tenants when set. */
    tenantId?: string
    /** Persist to a SQLite file at this path. In-memory storage is used when omitted. */
    dbPath?: string
    /** Upper bound for each LongMemory call in milliseconds. */
    timeoutMs?: number
}

export class LongMemoryUnavailableError extends Error {
    readonly cause?: unknown

    constructor(cause?: unknown) {
        super(
            'LongMemory is unavailable. It needs Node.js >= 20 and the optional "longmemory" package (pnpm add -O longmemory).',
        )
        this.name = 'LongMemoryUnavailableError'
        this.cause = cause
    }
}

export class LongMemoryTimeoutError extends Error {
    constructor(action: string, timeoutMs: number) {
        super(`LongMemory ${action} timed out after ${timeoutMs}ms`)
        this.name = 'LongMemoryTimeoutError'
    }
}

export class LongMemoryClient {
    private readonly options: Required<Pick<LongMemoryClientOptions, 'userId' | 'timeoutMs'>> &
        Pick<LongMemoryClientOptions, 'tenantId' | 'dbPath'>
    private handlePromise?: Promise<MemoryHandle>

    constructor(options: LongMemoryClientOptions) {
        if (!options.userId) {
            throw new RangeError('LongMemoryClient requires a non-empty userId')
        }

        const timeoutMs = options.timeoutMs ?? DEFAULT_TIMEOUT_MS
        if (!Number.isFinite(timeoutMs) || timeoutMs <= 0) {
            throw new RangeError('LongMemoryClient timeoutMs must be a positive finite number')
        }

        this.options = {
            userId: options.userId,
            tenantId: options.tenantId,
            dbPath: options.dbPath,
            timeoutMs,
        }
    }

    async ingest(text: string): Promise<IngestResult> {
        const handle = await this.handle()
        return this.withTimeout(handle.ingest({ user_id: this.options.userId, text }), 'ingest')
    }

    async recall(text: string, mode: LongMemoryRecallMode = 'strict'): Promise<RecallResult> {
        const handle = await this.handle()
        return this.withTimeout(handle.recall({ text, mode }), 'recall')
    }

    /** Releases the underlying store. A client that was never used closes as a no-op. */
    async close(): Promise<void> {
        const pending = this.handlePromise
        this.handlePromise = undefined
        if (!pending) {
            return
        }

        const handle = await pending.catch(() => undefined)
        if (handle) {
            await this.withTimeout(handle.close(), 'close')
        }
    }

    private handle(): Promise<MemoryHandle> {
        if (!this.handlePromise) {
            const pending = this.open()
            // Drop failures so a later call can retry instead of replaying the error.
            pending.catch(() => {
                if (this.handlePromise === pending) {
                    this.handlePromise = undefined
                }
            })
            this.handlePromise = pending
        }
        return this.handlePromise
    }

    private async open(): Promise<MemoryHandle> {
        let module: LongMemoryModule
        try {
            module = await import('longmemory')
        } catch (error) {
            throw new LongMemoryUnavailableError(error)
        }

        return this.withTimeout(module.createMemory(this.createMemoryParams()), 'open')
    }

    private createMemoryParams(): CreateMemoryParams {
        const { userId, tenantId, dbPath } = this.options
        const scoped = tenantId ? { user_id: userId, tenant_id: tenantId } : { user_id: userId }
        return dbPath ? { ...scoped, store: 'sqlite', db_path: dbPath } : scoped
    }

    private async withTimeout<T>(work: Promise<T>, action: string): Promise<T> {
        const { timeoutMs } = this.options
        let timer: ReturnType<typeof setTimeout> | undefined
        try {
            return await Promise.race([
                work,
                new Promise<never>((_, reject) => {
                    timer = setTimeout(() => reject(new LongMemoryTimeoutError(action, timeoutMs)), timeoutMs)
                }),
            ])
        } finally {
            if (timer !== undefined) {
                clearTimeout(timer)
            }
        }
    }
}
