# LongMemory (optional)

[LongMemory](https://github.com/CaviraOSS/LongMemory) is supported as an **opt-in** memory backend
for translation context. It is off by default, nothing from the package is loaded unless a client
is constructed, and every existing provider keeps working unchanged.

## Requirements

- Node.js **>= 20** (required by `longmemory`, which is ESM-only).
- The optional npm dependency:

    ```bash
    pnpm add -O longmemory
    ```

  `longmemory` is already declared under `optionalDependencies` in `package.json`, so installs
  that skip optional dependencies still build and run; availability is reported at runtime.

Only the official npm package is used here; the adapter calls `createMemory`, `ingest`, `recall`
and `close`. LongMemory also publishes a Python client, but this repository neither bundles nor
starts one; verify the pip distribution identity yourself before installing it.

## Usage

```ts
import { LongMemoryClient } from './common/longmemory'

const memory = new LongMemoryClient({
    userId: 'alice',
    tenantId: 'acme', // optional, isolates tenants
    timeoutMs: 10_000, // optional, defaults to 10s per call
})

try {
    await memory.ingest('I prefer TypeScript over JavaScript.')
    const answer = await memory.recall('Which language do I prefer?') // mode defaults to 'strict'
    console.log(answer)
} finally {
    await memory.close()
}
```

### Storage modes

- **In-memory** — omit `dbPath`. Nothing is written to disk; `close()` releases the store.
- **SQLite** — pass `dbPath: './longmemory.db'`; the adapter forwards
  `{ store: 'sqlite', db_path }` to `createMemory`.

Memory is scoped by `user_id` (plus `tenant_id` when set), so clients with different scopes do not
recall each other's data.

## Error handling

| Failure | Error |
| --- | --- |
| `longmemory` missing or not importable | `LongMemoryUnavailableError` |
| A call exceeds `timeoutMs` | `LongMemoryTimeoutError` |
| Empty `userId` or non-positive/non-finite `timeoutMs` | `RangeError` at construction |

An unused client closes as a no-op, and a failed `createMemory` call is retried on the next
operation rather than cached forever. When the optional dependency is not installed, importing
the module is harmless; the failure surfaces as `LongMemoryUnavailableError` for the caller.

## Tests

`src/common/__tests__/longmemory.test.ts` runs under Vitest (`pnpm test`) and covers the real
in-memory runtime (ingest/recall, tenant isolation) plus failure paths (missing module, timeouts,
retries, unused close).

## Native runtime note

`longmemory` ships native pieces (for example SQLite bindings). If your platform has no prebuilt
binary and no toolchain, `pnpm add -O longmemory` may fail; the adapter then stays dormant and
existing features are unaffected. End-to-end validation against a persistent SQLite file needs
that native runtime and is out of scope for the unit tests.
