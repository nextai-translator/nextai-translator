/**
 * Always an `Error` named `AbortError`, never `signal.reason`: a reason can be
 * any value, e.g. a string, which has no `name` for callers to check.
 */
export function createAbortError(): Error {
    const error = new Error('The operation was aborted.')
    error.name = 'AbortError'
    return error
}

export function throwIfAborted(signal?: AbortSignal | null): void {
    if (signal?.aborted) {
        throw createAbortError()
    }
}
