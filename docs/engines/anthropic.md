# Anthropic (`Claude`) engine

[中文版](./anthropic-cn.md) | [Provider architecture overview](../providers.md)

The Anthropic (`Claude`) engine dynamically discovers available models and capabilities from `GET /v1/models`, caches them for zero-latency translation requests, adapts thinking parameters per model generation, and includes targeted compatibility patches for legacy Claude models, third-party proxies, and userscript runtimes.

## Implementation map

Core logic spans three modules inside `src/common/engines/`:

- `src/common/engines/claude.ts`: Implements `Claude.listModels()` (paginated `/v1/models` fetch, proxy fallback, cache integration) and `Claude.sendMessage()` (capability lookup, wire payload construction, SSE stream filtering, and `[ttft]` metadata).
- `src/common/engines/claude-request.ts`: Houses version-parsing helpers (`isAdaptiveThinkingOnly()` and `effortForThinkingBudget()`) shared with capability heuristics and retained for backwards compatibility.
- `src/common/engines/model-capabilities.ts`: Implements `isClaudeRetiredModel()`, `parseAnthropicModelCapabilities()`, `resolveClaudeThinkingSpecFallback()`, `CLAUDE_FALLBACK_MODELS`, `sortThinkingLevels()`, `clampThinkingLevel()`, `formatThinkingLevelLabel()`, and `resolveActionThinking()`.

## Dynamic model discovery (`GET /v1/models`)

`Claude.listModels(apiKey, options)` replaces the previous hardcoded 10-model list with live discovery backed by `src/common/engines/model-cache.ts`.

### Request format and URL normalization

- **Empty API key:** Returns `[]` immediately without issuing a network request.
- **Endpoint construction:** Resolves `apiURL` via `normalizeClaudeApiUrl(options?.apiURL?.trim() || settings.claudeAPIURL)` (falling back to `https://api.anthropic.com` when empty or whitespace-only). Trailing slashes are trimmed; if `apiURL` already ends with `/v1`, the engine appends `/models`, otherwise it joins `/v1/models` (preventing `/v1/v1/models` on custom proxy URLs). Both `listModels()` and `sendMessage()` share the same default normalization so request URLs and capability cache keys always match.
- **Headers:** Sends `x-api-key`, `anthropic-version: 2023-06-01`, and `anthropic-dangerous-direct-browser-access: true` through `getUniversalFetch()`. This avoids adding new `host_permissions` to `src/browser-extension/manifest.ts`.
- **Pagination:** Requests `?limit=1000` and follows `has_more` with `after_id` for up to 5 pages (`CLAUDE_MAX_MODEL_PAGES = 5`), guarding against duplicate IDs and cyclic `last_id` values from non-compliant proxies.
- **Userscript runtime compatibility:** Checks `typeof resp.ok === 'boolean' ? resp.ok : resp.status >= 200 && resp.status < 300` and parses JSON through `safeReadJson()` (`try { return await resp.json() } catch { return undefined }`) because `userscriptFetch` omits `.ok` and implements `resp.json()` synchronously.

### Error handling and proxy fallback

| HTTP status / condition | Engine behavior | Cached? |
| --- | --- | --- |
| Empty or whitespace API key | Returns `[]` without fetching | No |
| `2xx` with valid `data` array | Filters retired models, parses capabilities, returns `IModel[]` | Yes (12 h TTL) |
| `404`, `405`, or `501` on page 0 | Falls back to `CLAUDE_FALLBACK_MODELS` (10 curated active models with resolved capabilities) | Yes (12 h TTL) |
| `401`, `403`, `429`, `5xx`, page > 0 error, or missing `data` array | Extracts server error message and throws | Never |

### Lifecycle filtering and custom model escape hatch

Anthropic announces deprecations well before model shutdown. To avoid hiding models that still work:

- When `raw.lifecycle` is present, **only `lifecycle === 'retired'`** models are excluded; both `active` and `deprecated` models remain selectable (`capabilities.deprecated` is still recorded).
- When a proxy omits `lifecycle`, `isClaudeRetiredModel()` excludes only known already-retired legacy IDs (`claude-2*`, `claude-instant-*`, `claude-3-sonnet-*`, and `claude-3-opus-*`).
- Users can always target any arbitrary or unlisted model ID via the model picker search (**Use {{model}}**) or legacy `CUSTOM_MODEL_ID` (`claudeCustomModelName`).

## Native capability parsing and dynamic thinking levels

When `/v1/models` returns Anthropic's native `capabilities` object, `parseAnthropicModelCapabilities()` prioritizes live API metadata over local heuristics:

1. **Token limits:** Captures positive `max_input_tokens` and `max_tokens` (falling back to `max_output_tokens`) as `maxInputTokens` and `maxOutputTokens`.
2. **Thinking support:**
   - If `capabilities.thinking.supported === false`, marks the model as non-thinking (`supported: false, mode: 'none'`).
   - If `capabilities.thinking.supported === true`, selects `mode: 'adaptive'` when `types.adaptive.supported === true` (or when `effort.supported === true` and `types.enabled.supported !== true`); otherwise selects `mode: 'budget'`.
   - Sets `canDisable` from `types.disabled.supported` when present as a boolean, falling back to `!isAdaptiveThinkingOnly(id)`.
3. **Open dynamic effort tiers:** When `mode === 'adaptive'` and `capabilities.effort?.supported === true`, the parser iterates `Object.entries(effort)` dynamically rather than checking a fixed allowlist. It skips non-active keys (`supported`, `off`, `none`, `auto`), keeps every valid `isThinkingLevel(key)` entry whose value has `{ supported: true }`, and sorts them via `sortThinkingLevels()`. If Anthropic adds a future tier (for example, `minimal` or `ultra`) or removes a tier, Settings and request serialization automatically adapt.
4. **Mandatory-thinking `offLevel`:** When `canDisable` is `false`, selects `'minimal'` if present in `levels`, otherwise `'low'`.
5. **Default active level:** Uses `'high'` for Opus 4.7+ and Sonnet 5.5 (`claude-opus-(4.7+|5+)` / `claude-sonnet-5.5`) and `'medium'` for other models, clamped against `levels`.

## Model generations and wire protocol matrix

When a model is served without native `capabilities` (or before the first catalog fetch), `resolveClaudeThinkingSpecFallback()` resolves the model family using the matrix below. `cap(N)` denotes `maxOutputTokens ? Math.min(N, maxOutputTokens) : N`.

| Model family | Mode | `canDisable` | Toggle OFF payload | Toggle ON active `levels` | Default level | Toggle ON payload |
| --- | --- | --- | --- | --- | --- | --- |
| **Claude 5.x & Opus 4.7+** (`claude-opus-5-5`, `claude-sonnet-5-5`, `claude-haiku-5-5`, `claude-fable-5*`, `claude-mythos-5*`, `claude-opus-4-7+`) | `adaptive` | `false` | `{ output_config: { effort: 'low' }, max_tokens: cap(16000) }` | `['low', 'medium', 'high', 'xhigh', 'max']` | `'high'` (Opus 4.7+ / Sonnet 5.5), `'medium'` (Haiku 5.5 / others) | `{ thinking: { type: 'adaptive' }, output_config: { effort }, max_tokens: cap(32000 or 64000) }` |
| **Claude 4.6** (`claude-opus-4-6*`, `claude-sonnet-4-6*`, including dated IDs such as `claude-opus-4-6-20260205`) | `adaptive` | `true` | `{ temperature: 0, max_tokens: cap(4096) }` | `['low', 'medium', 'high', 'max']` | `'medium'` | `{ thinking: { type: 'adaptive' }, output_config: { effort }, max_tokens: cap(32000 or 64000) }` |
| **Claude 3.7 – 4.5 & unknown custom gateway IDs** (`claude-3-7-sonnet*`, `claude-*-4-*`, `claude-*-4-5*`, `my-claude-deployment`) | `budget` | `true` | `{ temperature: 0, max_tokens: cap(4096) }` | `['low', 'medium', 'high']` | `'medium'` | `{ thinking: { type: 'enabled', budget_tokens }, max_tokens: cap(Math.max(16384, budget + 4096)) }` |
| **Claude 3.5 & Claude 3** (`claude-3-5-sonnet*`, `claude-3-5-haiku*`, `claude-3-haiku*`, `claude-3-sonnet*`, `claude-3-opus*`) | `none` | `true` | `{ temperature: 0, max_tokens: cap(4096) }` | `[]` (UI hidden) | `'medium'` | `{ temperature: 0, max_tokens: cap(4096) }` (thinking omitted) |

In `adaptive` mode, standard tiers (`minimal`, `low`, `medium`, `high`) request `max_tokens: cap(32000)`, while higher and future dynamic tiers (`xhigh`, `max`, `ultra`, and similar) request `max_tokens: cap(64000)`.

## Legacy model and proxy compatibility patches

Because Claude's API contract changed across generations (and third-party gateways frequently alter model IDs or omit metadata), the engine isolates legacy behavior in thin, targeted patches instead of complicating the unified UI.

### 1. Legacy budget protocol (`Claude 3.7`, `Claude 4`, `Claude 4.5`)

Older thinking-capable Claude models reject `thinking: { type: 'adaptive' }` and `output_config.effort`, requiring `thinking: { type: 'enabled', budget_tokens }`.

- **Budget mapping:** Active UI levels map to `{ low: 5000, medium: 10000, high: 20000 }` inside `model-capabilities.ts`. Higher saved levels (`xhigh`, `max`) automatically clamp downward to `high` (`20000`), and unknown dynamic tiers fall back to `medium` (`10000`).
- **Low `maxOutputTokens` budget safety patch (`src/common/engines/claude.ts`):** Anthropic requires `1024 <= budget_tokens < max_tokens`. If cached metadata from a model or proxy reports `maxOutputTokens <= 2048` (too small to safely fit a `>= 1024` thinking budget plus answer tokens), the engine omits `thinking` and sends `{ temperature: 0, max_tokens: cap(4096) }` (recording `thinking=off:budget-cap`). When `maxOutputTokens > 2048`, the engine clamps `budget = Math.max(1024, Math.min(rawBudget, maxOutputTokens - 1024))` and caps `max_tokens = Math.min(Math.max(16384, budget + 4096), maxOutputTokens)` so `budget_tokens < max_tokens` always holds.

### 2. Non-thinking legacy suppression (`Claude 3.5` and `Claude 3`)

Previously, legacy Claude 3.5 models fell through to the budget branch and could receive `thinking: { type: 'enabled' }`, causing HTTP 400 rejections from Anthropic.

- `resolveClaudeThinkingSpecFallback()` explicitly marks `claude-3-5-*`, `claude-3.5-*`, `claude-3-haiku*`, `claude-3-sonnet*`, and `claude-3-opus*` as `supported: false, mode: 'none'`.
- `Claude.sendMessage()` omits all `thinking` and `output_config` fields and sends `{ temperature: 0, max_tokens: cap(4096) }` even if thinking is enabled globally or a legacy caller passes `thinkingBudget`.
- Settings hides both **Enable Thinking** and **Thinking Level**, and `Translator` suppresses the `· Thinking Mode` badge.

### 3. Claude 4.6 transition models (`opus-4-6`, `sonnet-4-6`)

Claude 4.6 sits between legacy 4.5 budget models and 4.7+/5.x mandatory-adaptive models:

- It uses `adaptive` thinking with `['low', 'medium', 'high', 'max']` (no `xhigh`; selecting `xhigh` clamps to `high`), while still permitting `temperature: 0` when thinking is disabled (`canDisable: true`).
- The fallback matcher `/^claude-(?:opus|sonnet)-4[.-]6(?=$|[-.@])/i` handles both hyphen/dot separators and dated snapshots (such as `claude-opus-4-6-20260205` and `anthropic.claude-sonnet-4.6`) without falsely matching hypothetical higher minor versions like `claude-opus-4-60`.

### 4. Mandatory-thinking 4.7+ and 5.x models (`isAdaptiveThinkingOnly`)

Models matched by `isAdaptiveThinkingOnly()` in `src/common/engines/claude-request.ts` (`opus-4-7+`, `opus/sonnet/haiku 5+`, `fable 5+`, `mythos 5+`) return HTTP 400 if sent `temperature: 0`, `thinking: { type: 'enabled', budget_tokens }`, or `thinking: { type: 'disabled' }`.

- When **Enable Thinking** is off, the engine omits `temperature` and `thinking`, sending `{ output_config: { effort: spec.offLevel }, max_tokens: cap(16000) }` (`offLevel` is `'low'`, or `'minimal'` if a future model advertises `minimal`) to minimize TTFT.
- Settings displays a caption clarifying that the model always thinks and runs at its lowest effort when the toggle is off.

### 5. Legacy `thinkingBudget` caller precedence

Direct callers or older tests that invoke `Claude.sendMessage({ thinkingBudget })` without `thinkingEnabled` or `thinkingLevel` remain fully supported. Resolution order in `Claude.sendMessage()` is:

1. `req.thinkingEnabled` (and `req.thinkingLevel ?? settings.claudeThinkingLevel ?? spec.defaultLevel`) — used by `src/common/translate.ts`. Note that `translate.ts` leaves `thinkingLevel` as `undefined` when unset so the engine applies each model's `spec.defaultLevel` (for example, `'high'` on `claude-opus-5-5`, `'medium'` on `claude-haiku-5-5`).
2. `req.thinkingBudget` — treated as `thinkingEnabled = req.thinkingBudget > 0`, mapped to `effortForThinkingBudget(req.thinkingBudget)` on adaptive models or sent directly as `budget_tokens` on legacy budget models.
3. `settings.claudeThinking` and `settings.claudeThinkingLevel ?? spec.defaultLevel`.

### 6. Gateway prefixes and unversioned custom deployments

- `normalizeModelId()` strips `models/`, `anthropic.`, and `anthropic/` prefixes (for example, AWS Bedrock `anthropic.claude-haiku-5-5` or gateway `anthropic/claude-opus-4.7`), and version matchers accept both `-` and `.` separators.
- Unversioned custom deployment names (for example, `my-claude-deployment`) return `isAdaptiveThinkingOnly() === false` and default to legacy `budget` mode (`canDisable: true`), preserving the exact payload shape previously sent to custom gateways.

### 7. SSE delta filtering and `[ttft]` telemetry

- During SSE streaming, `Claude.sendMessage()` ignores `thinking_delta`, `signature_delta`, and empty `text_delta` chunks so `markPerf('first-token')` and `onMessage` fire only on real visible output.
- Before calling `markPerf('request')`, the engine records `setPerfMeta('model', model)` and `setPerfMeta('thinking', perfThinking)` with values `unsupported`, `off`, `off:<offLevel>`, `off:budget-cap`, `adaptive:<effort>`, or `budget:<level>`. See [Translation latency](../performance.md) for inspecting traces.

## Settings, per-action overrides, and sync compatibility

- **Backwards-compatible settings keys:** Global Claude settings continue to bind to `settings.claudeThinking` and `settings.claudeThinkingLevel` (already synced via WebDAV in `src/common/webdav-merge.ts`), preserving existing user configurations while removing the duplicate legacy **Enable Extended Thinking** block and hiding the generic bottom **Enable Thinking** checkbox when Claude is selected.
- **Debounced URL editing:** Editing **API URL** (`claudeAPIURL`) debounces `/v1/models` reloads by 300 ms and requires a valid `http(s)://` prefix, while clicking **Refresh models** fetches immediately with `forceRefresh: true`.
- **Per-action overrides:** Both **Settings → Per-Action Model** and the custom action form (`src/common/components/ActionForm.tsx`) provide **Override thinking settings**, resolve empty action model fields against the global Claude model (`CUSTOM_MODEL_ID` → `claudeCustomModelName`), and send `null` clear sentinels on updates so clearing overrides works reliably across Chromium MV3 IPC and WebDAV sync.
