# Google (`Gemini`) engine

[中文版](./gemini-cn.md) | [Provider architecture overview](../providers.md)

The Google (`Gemini`) engine dynamically discovers active chat models and thinking capabilities from `GET /v1beta/models`, caches them via the shared cross-target model cache for zero-latency translation requests, filters out non-chat and deprecated/auto-routed models, adapts `thinkingLevel` and legacy `thinkingBudget` parameters per generation, filters `part.thought === true` SSE stream segments, and emits `[ttft]` latency telemetry.

## Implementation map

Core logic spans two modules inside `src/common/engines/`:

- `src/common/engines/gemini.ts`: Implements `Gemini.listModels()` (paginated `/v1beta/models` fetch, non-chat and deprecation filtering, cache integration) and `Gemini.sendMessage()` (0 ms capability lookup, `thinkingConfig` construction, multi-part SSE thought filtering, and `[ttft]` metadata), plus `resolveGeminiThinkingConfig()`.
- `src/common/engines/model-capabilities.ts`: Implements `isGeminiChatModel()`, `isGeminiDeprecatedModel()`, `parseGeminiModelCapabilities()`, `resolveGeminiThinkingSpecFallback()`, `clampThinkingLevel()`, `resolveActionThinking()`, and `buildTranslationThinkingCacheKey()`.

## Dynamic model discovery (`GET /v1beta/models`)

`Gemini.listModels(apiKey, options)` replaces the previous ad-hoc `gemini-model-capabilities` storage logic with the unified cache in `src/common/engines/model-cache.ts`.

### Request format, pagination, and URL normalization

- **Empty API key:** Returns `[]` immediately without issuing a network request.
- **Endpoint construction:** Resolves `apiURL` via `normalizeGeminiApiUrl(options?.apiURL?.trim() || settings.geminiAPIURL)` (falling back to `https://generativelanguage.googleapis.com`). Trailing slashes are stripped; if `apiURL` already ends with `/v1beta`, the engine uses it as-is, otherwise it joins `/v1beta` (preventing `/v1beta/v1beta/models` on custom proxy URLs). Both `listModels()` and `sendMessage()` share the exact same normalization so cache keys always match.
- **Pagination:** Queries `?key=<apiKey>&pageSize=1000` and follows `nextPageToken` for up to 10 pages (`GEMINI_MAX_MODEL_PAGES = 10`), guarding against duplicate model IDs and cyclic page tokens.
- **Userscript runtime compatibility:** Checks `typeof resp.ok === 'boolean' ? resp.ok : resp.status >= 200 && resp.status < 300` and parses JSON through `safeReadJson()` (`try { return await resp.json() } catch { return undefined }`), supporting `userscriptFetch` responses that omit `.ok` and implement `resp.json()` synchronously.
- **Display metadata:** Strips the `models/` prefix via `normalizeModelId()` for `IModel.id`, preserves `displayName` for UI chip labels (`IModel.name`, falling back to `id`), and retains `description` for tooltips and model picker details.

### Error handling and caching policy

| HTTP status / condition | Engine behavior | Cached? |
| --- | --- | --- |
| Empty or whitespace API key | Returns `[]` without fetching | No |
| `2xx` with valid JSON object and `models` array | Filters non-chat and deprecated/restricted models, parses capabilities, returns `IModel[]` | Yes (12 h TTL) |
| `2xx` with valid JSON object omitting `models` (empty protobuf response) | Stops pagination and returns accumulated `IModel[]` | Yes (12 h TTL) |
| `2xx` with non-JSON / HTML body (misconfigured proxy or captive portal) | Throws `Failed to fetch Gemini models: <status> <statusText>` | Never |
| Non-`2xx` (`400`, `401`, `403`, `429`, `5xx`, etc.) | Extracts `error.message` (or status fallback) and throws | Never |

### Non-chat and deprecation filtering

Unlike Anthropic—where announced-deprecated models remain selectable until `lifecycle === 'retired'`—Gemini silently auto-routes deprecated endpoints to replacement models and restricts legacy 2.5 endpoints for new accounts. `Gemini.listModels()` therefore applies strict filtering while preserving a manual escape hatch:

1. **Non-chat exclusion (`isGeminiChatModel`):**
   - Requires `supportedGenerationMethods.includes('generateContent')` whenever `supportedGenerationMethods` is an array.
   - Excludes dedicated non-chat or specialized modalities unsuitable for translation workflows: `nano-banana`, `imagen`, `-image`, `image-generation`, `-tts`, `-live`, `veo`, `lyria`, `native-audio`, `embedding`, `aqa`, `robotics`, `computer-use`, `deep-research`, `omni`, `genie` (interactive world model), `transcribe` (dedicated STT), `antigravity` (managed sandbox agent), `decision` (zero-output Decisions API classifier), and `-customtools` (specialized tool-calling duplicate variant).
   - Active open-weight chat models (`gemma-4-*`, `gemma-3-*`) are intentionally retained.
2. **All-deprecated and new-user-restricted exclusion (`isGeminiDeprecatedModel`):**
   - Excludes legacy generations, auto-routed models, shut-down previews, and new-user-restricted 2.5 endpoints: `gemini-1.*`, `gemini-2.0-*`, `gemini-2.5-*` (including `gemini-2.5-flash-lite`, which returns HTTP 404 for accounts without prior 2.5 usage), `gemini-3-pro-preview`, `gemini-3.1-flash-lite-preview`, `gemini-3.5-flash` (auto-routes to `gemini-3.6-flash`; preserves active `gemini-3.5-flash-lite`), `gemini-3.7-flash`, `gemini-4-argon`, `gemini-exp-*`, `gemma-2-*`, and unversioned `gemini-pro` / `gemini-pro-vision` / `gemini-ultra` (explicitly preserving active aliases `gemini-flash-latest`, `gemini-flash-lite-latest`, and `gemini-pro-latest`).
   - Also excludes models whose `description` notes `deprecated` or `discontinued`, after stripping negated reference phrases (such as `"Replacement for the deprecated ..."` or `"Replaces the deprecated ..."`) so active replacements are not falsely excluded while mixed descriptions like `"Deprecated. Replaces the deprecated ..."` are still caught.
3. **Custom model escape hatch:** Users with legacy 2.5 access or specialized needs can enter any model ID via the model picker search (**Use {{model}}**), and previously selected models remain visible in Settings via `currentOption`.

## Native capability parsing vs. proxy fallback

Google's official `/v1beta/models` response sets `thinking: true` on thinking-capable models and omits the `thinking` field on non-thinking models, whereas third-party Gemini proxies frequently omit `thinking` on every entry.

`parseGeminiModelCapabilities(raw, { apiReportsThinking })` handles both cleanly:

- `apiReportsThinking` is computed once across all fetched pages (`rawModels.some((m) => typeof m?.thinking === 'boolean')`).
- If `raw.thinking === false`, or if `apiReportsThinking === true && raw.thinking !== true` (official API response omitting `thinking` on a non-thinking model), the model is marked `supported: false, mode: 'none'`.
- Otherwise (`raw.thinking === true`, or a proxy omitting `thinking` on all models), the parser delegates to `resolveGeminiThinkingSpecFallback(raw.name)` so thinking controls work accurately behind proxies without breaking non-thinking models like `gemma-3-*`.
- Positive `inputTokenLimit` and `outputTokenLimit` are captured as `maxInputTokens` and `maxOutputTokens`.

## Model generations and wire protocol matrix

`resolveGeminiThinkingSpecFallback()` and `buildGeminiThinkingConfig()` resolve `generationConfig.thinkingConfig` across all Gemini and Gemma generations as follows:

| Model family | Mode | `canDisable` | Toggle OFF payload | Toggle ON active `levels` | Default level | Toggle ON payload |
| --- | --- | --- | --- | --- | --- | --- |
| **Gemini 4 Neon & Hydrogen** (`gemini-4-neon*`, `gemini-4-hydrogen*`) | `level` | `false` | `{ thinkingLevel: 'low' }` | `['low', 'medium', 'high', 'xhigh']` | `'high'` | `{ thinkingLevel: clamped }` |
| **Gemini 4 Carbon & other Gemini 4** (`gemini-4-carbon*`, manual `gemini-4-argon*`) | `level` | `false` | `{ thinkingLevel: 'low' }` | `['low', 'medium', 'high']` | `'medium'` | `{ thinkingLevel: clamped }` |
| **Gemini 3.8 / 3.7 Flash, 3.1 Pro, `flash-latest`, `pro-latest`, future `major >= 3`** (`gemini-3.8-flash*`, manual `gemini-3.7-flash*`, `gemini-3.1-pro-preview*`, `gemini-flash-latest`, `gemini-pro-latest`) | `level` | `false` | `{ thinkingLevel: 'low' }` | `['low', 'medium', 'high']` | `'high'` (`3.1-pro`), `'medium'` (others) | `{ thinkingLevel: clamped }` |
| **Minimal-capable 3.x Flash, Flash-Lite & Robotics ER 2** (`gemini-3.6-flash*`, manual `gemini-3.5-flash*`, `gemini-3.5-flash-lite*`, `gemini-3.1-flash-lite*`, `gemini-3-flash-preview*`, `gemini-flash-lite-latest`, `robotics-er-2*`) | `level` | `false` | `{ thinkingLevel: 'minimal' }` | `['low', 'medium', 'high']` | `'high'` (`3-flash-preview`, `robotics-er-2`), `'medium'` (others) | `{ thinkingLevel: clamped }` |
| **Gemini 3 Pro Preview** (manual `gemini-3-pro-preview*`) | `level` | `false` | `{ thinkingLevel: 'low' }` | `['low', 'high']` | `'high'` | `{ thinkingLevel: clamped }` |
| **Gemma 4** (`gemma-4*`, e.g., `gemma-4-26b-a4b-it`, `gemma-4-31b-it`) | `level` | `false` | `{ thinkingLevel: 'minimal' }` | `['high']` (toggle-only, selector hidden) | `'high'` | `{ thinkingLevel: 'high' }` |
| **Gemini 2.5 Flash & Flash-Lite** (manual `gemini-2.5-flash*`, `gemini-2.5-flash-lite*`) | `budget` | `true` | `{ thinkingBudget: 0 }` | `['low', 'medium', 'high']` | `'medium'` | `{ thinkingBudget: 1024 \| 8192 \| 24576 }` |
| **Gemini 2.5 Pro** (manual `gemini-2.5-pro*`) | `budget` | `false` | `{ thinkingBudget: 128 }` | `['low', 'medium', 'high']` | `'medium'` | `{ thinkingBudget: 1024 \| 8192 \| 24576 }` |
| **Non-thinking & unclassified** (API `thinking: false`, `gemma-3-*`, `gemini-2.0-*`, `gemini-1.*`, non-thinking modalities, unknown families) | `none` | `true` | Omit `thinkingConfig` | `[]` (UI hidden) | `'medium'` | Omit `thinkingConfig` |

When switching between models with different tier sets (for example, `gemini-4-neon` at `'xhigh'` → `gemini-4-carbon`, or `'medium'` → manual `gemini-3-pro-preview`), `clampThinkingLevel()` automatically clamps downward to the nearest supported tier (`'high'` and `'low'`, respectively) so invalid levels are never sent on the wire.

## Legacy model and compatibility patches

### 1. Legacy Gemini 2.5 budget protocol and new-user 404 protection

- **Default list exclusion:** Google restricts all Gemini 2.5 models (`gemini-2.5-flash-lite`, `gemini-2.5-flash`, `gemini-2.5-pro`) to accounts with prior 2.5 usage—new accounts receive HTTP 404 even though `/v1beta/models` still lists `gemini-2.5-flash-lite`. Excluding `^gemini-2\.5(?=$|[-.])` prevents new users from selecting broken entries.
- **Manual fallback patch:** Accounts with legacy 2.5 access can still type any `gemini-2.5-*` ID via **Use {{model}}**. `resolveGeminiThinkingSpecFallback()` maps UI tiers `{ low: 1024, medium: 8192, high: 24576 }`, sends `thinkingBudget: 0` when disabling `2.5-flash*`, and sends `thinkingBudget: 128` (the documented minimum) when disabling `2.5-pro*` instead of `0` (which causes HTTP 400).

### 2. Minimal-level rejection safety (`3.8+`, `Pro`, `Gemini 4` vs. `3.6`/`3.5`/`Flash-Lite`/`Robotics ER 2`/`Gemma 4`)

- Sending `thinkingLevel: 'minimal'` to `gemini-4-*`, `gemini-3.8-flash`, or `*-pro*` causes HTTP 400. The fallback table restricts `offLevel: 'minimal'` strictly to verified minimal-capable families (`gemini-3.6-flash*`, manual `gemini-3.5-flash*`, `gemini-3.5-flash-lite*`, `gemini-3.1-flash-lite*`, `gemini-3-flash*`, `gemini-flash-lite-latest`, `robotics-er-2*`, and `gemma-4*`) and uses `'low'` for `gemini-4-*`, `gemini-3.8-flash*`, `*-pro*`, and unknown `major >= 3` models.
- Manually entered `gemini-3.1-pro-preview-customtools` is excluded from the non-thinking modality blacklist so it still inherits `gemini-3.1-pro`'s thinking spec.

### 3. Gemma 4 toggle-only UI and multi-part `part.thought` SSE filtering

- Gemma 4 exposes only a binary thinking mode (`minimal` off / `high` on). Because `spec.levels` has length 1 (`['high']`), Settings and ActionForm automatically hide the redundant **Thinking Level** segmented control while keeping **Enable Thinking** visible.
- During streaming, `Gemini.sendMessage()` iterates every entry in `candidate.content?.parts`, skips any part with `part.thought === true` or empty/non-string `text` (including `thoughtSignature` parts), joins all visible text parts in the chunk, and fires `markPerf('first-token')` only on the first visible non-thought text. This prevents Gemma 4 and Gemini reasoning summaries from leaking into translation output and measures thinking duration accurately in `first-byte -> first-token`.

### 4. `models/` prefix and legacy per-action state isolation

- `normalizeModelId()` strips leading `models/` before both cache lookups and `:streamGenerateContent` URL assembly, preventing `/v1beta/models/models/...` requests and cache misses when users paste full resource names.
- In `src/common/translate.ts`, `Settings.tsx`, `ActionForm.tsx`, and `Translator.tsx`, `resolveActionThinking(action, 'Gemini')` ignores legacy `{ thinking: false, thinkingLevel: <defined> }` action records left over from older versions (inheriting global settings instead), while honoring explicit `{ thinking: false }` (without `thinkingLevel`) as a per-action OFF override.

### 5. `[ttft]` telemetry and translation cache key parity

- Before calling `markPerf('request')`, `Gemini.sendMessage()` records `setPerfMeta('model', model)` and `setPerfMeta('thinking', perfThinking)` with values `unsupported`, `off`, `off:minimal`, `off:low`, `level:<tier>`, or `budget:<tier>`. Note that Gemini thinking time without `includeThoughts` typically appears in `dispatch -> headers` (`rust.send`), whereas Gemma 4 thought streams appear in `first-byte -> first-token`. See [Translation latency](../performance.md).
- `Translator.tsx` includes effective provider, normalized model ID, and `buildTranslationThinkingCacheKey()` in the in-memory LRU `cachedKey` (reading fresh settings via `settingsRef`) so toggling **Enable Thinking** or switching `geminiThinkingLevel` never returns stale `cache-hit` results.

## Settings, per-action overrides, and sync compatibility

- **Settings keys:** Global Gemini toggle reuses `settings.thinkingEnabled` (via a single shared `<FormItem name='thinkingEnabled'>` in `Settings.tsx` so `rc-field-form` never registers duplicate fields), paired with portable `settings.geminiThinkingLevel?: ThinkingLevel` validated by `isThinkingLevel()` in `src/common/settings-schema.ts` and synchronized via `src/common/webdav-merge.ts`.
- **Debounced URL editing:** Editing **API URL** (`geminiAPIURL`) debounces `/v1beta/models` reloads by 300 ms and pauses fetches while invalid, while **Refresh models** bypasses cache immediately with `forceRefresh: true`.
- **Per-action overrides:** **Settings → Per-Action Model** and `src/common/components/ActionForm.tsx` provide **Override thinking settings** for Gemini, fall back empty action model fields to `settings.geminiAPIModel`, default visually and on save to each model's native `spec.defaultLevel` (for example, `'high'` on `gemini-4-neon`, `'medium'` on `gemini-4-carbon`), and send `null` clear sentinels on updates for Chromium MV3 IPC and WebDAV sync reliability.
