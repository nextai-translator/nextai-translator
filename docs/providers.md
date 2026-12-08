# Dynamic provider model discovery, caching, and thinking levels

[中文版](./providers-cn.md)

This guide documents the shared dynamic model discovery, cross-target capability caching, open dynamic thinking-level system, and per-action override behavior implemented in NextAI Translator. The architecture extends high-level engine contracts in a backwards-compatible way so new providers can opt in incrementally without disturbing existing engines.

> [!NOTE]
> **Current rollout scope:** **Anthropic (`Claude`)** and **Google (`Gemini`)** are enabled on this architecture today. All other 15 providers (`OpenAI`, `MiniMax`, `DeepSeek`, `Ollama`, `Groq`, `Azure`, `Cohere`, `OpenRouter`, `LiteLLM`, `Moonshot`, `Cerebras`, `TeamoRouter`, `ChatGPT`, `Kimi`, and `ChatGLM`) keep their existing model listing, thinking controls, and request payloads unchanged.

## Provider rollout status

The following table summarizes which providers currently use the dynamic capability pipeline and where their detailed engine documentation lives.

| Provider | Dynamic model list & cache | Per-model dynamic thinking levels | Reference |
| --- | --- | --- | --- |
| **Anthropic (`Claude`)** | Enabled (`GET /v1/models`, 12 h cache, proxy fallback) | Enabled (native API discovery + family fallback) | [Anthropic (`Claude`) engine guide](./engines/anthropic.md) |
| **Google (`Gemini`)** | Enabled (`GET /v1beta/models`, pagination, 12 h cache, non-chat & deprecation filter) | Enabled (native `thinking` flag + family fallback, `thinkingLevel` / `thinkingBudget`) | [Google (`Gemini`) engine guide](./engines/gemini.md) |
| **All other 15 providers** | Unchanged (existing implementation) | Unchanged (existing UI and request parameters) | Existing provider guides in `docs/` |

## Shared engine contracts

Shared contracts live in `src/common/engines/interfaces.ts` and `src/common/engines/abstract-engine.ts`. Every addition is optional so unchanged engines require no edits.

- **`IModel.capabilities` (`IModelCapabilities`):** Carries per-model metadata discovered from provider APIs or fallbacks, including `chat`, `deprecated`, `retired`, `maxInputTokens`, `maxOutputTokens`, and `thinking` (`IModelThinkingSpec`).
- **`IModelThinkingSpec`:** Describes whether a model supports thinking (`supported`), its wire protocol (`mode`: `'none' | 'level' | 'effort' | 'budget' | 'adaptive'`), whether thinking can be disabled (`canDisable`), the lowest safe wire level when the toggle is off (`offLevel`: `'off' | 'none' | 'minimal' | 'low'`), the active levels shown when the toggle is on (`levels`), the default active level (`defaultLevel`), and an optional legacy token budget map (`budgetMap`).
- **`IListModelsOptions`:** Optional second parameter on `IEngine.listModels(apiKey, options?)` passing `{ forceRefresh?, apiURL?, noModelsAPISupport? }` so the model picker can force-refresh cached catalogs or query an unsaved API URL.
- **`IMessageRequest`:** Adds optional `thinkingEnabled?: boolean` and `thinkingLevel?: ThinkingLevel` while retaining `thinkingBudget?: number` for legacy callers and tests.

## Open dynamic thinking levels

Instead of maintaining a closed static allowlist of thinking tiers in `src/common/constants.ts`, the app treats thinking levels as an open string format so newly introduced provider tiers work automatically without an app release.

- **Type and format validator (`src/common/engines/interfaces.ts`):** `ThinkingLevel` is an open `string` type paired with `KnownThinkingLevel` (`'minimal' | 'low' | 'medium' | 'high' | 'xhigh' | 'max'`) for ordering, localization, and clamping metadata. `isThinkingLevel()` validates persisted and synced values against `/^[a-z][a-z0-9_-]{0,31}$/` in both `src/common/settings-schema.ts` and `src/common/webdav-action-settings.ts`.
- **Sorting (`sortThinkingLevels` in `src/common/engines/model-capabilities.ts`):** Deduplicates levels, excludes non-active control keys (`supported`, `off`, `none`, `auto`), places known tiers in canonical order (`minimal` through `max`), and appends newly discovered unknown tiers (for example, `ultra`) in API order.
- **Label formatting (`formatThinkingLevelLabel`):** Uses a prototype-safe `switch` statement to map known tiers to localized strings (**Minimal**, **Low**, **Medium**, **High**, **Extra high**, **Maximum**) and title-cases unknown dynamic tiers (for example, `ultra` renders as `Ultra` and `super_high` renders as `Super high`).
- **Cross-model clamping (`clampThinkingLevel`):** Preserves the selected tier whenever the active model supports it, clamps unsupported known tiers downward to the nearest supported lower tier (or the lowest supported tier if none is lower), and falls back unsupported unknown tiers to `spec.defaultLevel`. Settings computes the clamped selection purely during render without mutating unsaved form state.

## Cross-target zero-latency model cache

Model catalog and capability caching lives in `src/common/engines/model-cache.ts` and is designed to keep translation time-to-first-token (`[ttft]`) unaffected. See [Translation latency](./performance.md) for how `[ttft]` traces measure hot-path overhead.

- **Cache key privacy:** Entries are keyed by `${provider}:${normalizedApiUrl}:${fnv1aHash(firstNormalizedApiKey)}`. Only an irreversible 32-bit FNV-1a hash of the first non-empty comma-separated API key is stored; raw API keys are never persisted in cache storage.
- **Zero network calls on the translation hot path:** `sendMessage()` reads `getCachedModelCapabilities()`, which checks an in-memory `Map` synchronously (0 ms), hydrates at most once from persistent storage on a cold start, and applies a 5-second negative-cache TTL (`NEGATIVE_CACHE_TTL_MS`) on misses to avoid repeated storage reads during bursts. It never triggers a `/models` network request.
- **TTL, deduplication, and refresh safety:** Catalog entries expire after 12 hours (`MODEL_CACHE_TTL_MS`). Concurrent `listModels()` calls share a single in-flight promise (`inFlight` map), manual refresh (`forceRefresh: true`) bypasses the cache, errors are never cached, and stale cold storage hydrations cannot overwrite a newer in-memory refresh.
- **Cross-target persistence (never written to `storage.sync` or `config.json`):**
  - **Browser extension (Chromium / Firefox):** Stores catalogs in `browser.storage.local` under `model-catalog-cache:v1` and listens to `browser.storage.onChanged` (`areaName === 'local'`) to immediately synchronize in-memory caches across the options page, popup, background service worker, and content scripts.
  - **Desktop app (Tauri / Electron):** Lazily imports the Dexie `LocalDB` schema v7 `modelCache` table (`src/common/internal-services/db.ts`). On cache writes, updates `localStorage` key `nextai-model-cache-rev` and listens to both `window` `storage` events and Tauri's `configUpdatedEvent`, so clicking **Refresh models** in the settings window invalidates the translator window immediately even before saving settings.
  - **Userscript:** Uses dedicated `GM.getValue` and `GM.setValue` storage under `__nextai_model_catalog_cache_v1`.
  - **Tests and fallback:** Safely degrades to an in-memory `Map` when platform storage APIs are absent.

## Unified thinking UI and per-action overrides

For enabled providers (currently **Claude** and **Gemini**), Settings, ActionForm, and Translator follow a single consistent interaction model.

1. **Global Settings (`src/common/components/Settings.tsx`):**
   - `APIModelSelector` tracks manual refreshes with a delta ref so `forceRefresh` does not latch after one click, debounces edits to custom API URLs by 300 ms while executing manual refreshes immediately, and surfaces loaded `IModel[]` capabilities to the thinking controls.
   - Non-thinking models (`spec.supported === false`) hide both **Enable Thinking** and **Thinking Level**.
   - Models that cannot disable thinking (`spec.canDisable === false`) show a caption when the toggle is off explaining that the lowest effort level is used.
   - When **Enable Thinking** is on, **Thinking Level** renders only the active native tiers supported by the selected model (with no extra `Provider default` or `auto` option) and hides the selector if a model exposes only one active tier.
2. **Per-Action Overrides (`PerActionModelConfig` and `src/common/components/ActionForm.tsx`):**
   - Actions use an explicit **Override thinking settings** checkbox so you can distinguish between inheriting global thinking settings and explicitly forcing thinking off for a single action.
   - To survive Chromium MV3 `chrome.runtime.sendMessage` JSON serialization (which strips `undefined` properties), `IUpdateActionOption` (`src/common/internal-services/action.ts`) accepts `null` clear sentinels on `provider`, `apiModel`, `thinking`, and `thinkingLevel`. `actionInternalService.update()` iterates only `Object.entries(opt)`, deletes any `null` or `undefined` keys without disturbing unrelated fields on partial updates (such as reordering `idx`), and persists the record via `put()`. `actionInternalService.create()` normalizes any `null` to `undefined` so [WebDAV settings sync](./webdav-settings-sync.md) never encounters invalid `null` fields.
3. **Translator Badge & Result Cache (`src/common/components/Translator.tsx`):**
   - Displays `· Thinking Mode` only when the effective provider and model actually support thinking and the effective thinking toggle (per-action override or global setting) is enabled.
   - Includes effective provider, normalized model ID, and `buildTranslationThinkingCacheKey()` (reading fresh settings via `settingsRef`) in the in-memory LRU `cachedKey` so toggling thinking or switching thinking levels never returns stale `cache-hit` results.

## Engine guides

- [Anthropic (`Claude`) engine guide](./engines/anthropic.md) — Dynamic `/v1/models`, capability parsing, wire protocol matrix, legacy model compatibility patches, and `[ttft]` telemetry.
- [Google (`Gemini`) engine guide](./engines/gemini.md) — Paginated `/v1beta/models`, non-chat & deprecation/2.5 filtering, `thinkingLevel`/`thinkingBudget` matrix, `part.thought` SSE filtering, and `[ttft]` telemetry.
- [Translation latency (`[ttft]`)](./performance.md) — Reading `model` and `thinking` trace metadata.
- [WebDAV settings sync](./webdav-settings-sync.md) — How dynamic `thinkingLevel` settings and action overrides synchronize across devices.
