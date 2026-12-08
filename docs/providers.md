# Dynamic provider model discovery and thinking levels

[中文版](./providers-cn.md)

This document outlines the shared model discovery, raw capability caching, dynamic thinking-level controls, and per-action override architecture currently enabled for **Anthropic (`Claude`)** and **Google (`Gemini`)**. All other providers keep their existing model listing, UI controls, and request payloads unchanged.

## Model discovery and saved-URL safety

- **`IEngine.listModels(apiKey)`:** Keeps the single-argument contract shared by all providers. `Claude` (`GET /v1/models`) and `Gemini` (`GET /v1beta/models`) always read their API base URL from saved settings (`getSettings()`), never from unsaved form inputs, and deduplicate concurrent calls in-flight (`dedupeInFlightModels()`).
- **Settings workflow:** Editing **API URL** for Claude or Gemini never fires requests while typing or on blur. While the URL has unsaved edits, the form's API key is neither sent to the saved endpoint nor saved on blur, so a key and its URL are always stored and used as a pair. Saving a changed URL clears stale in-memory model metadata and reloads the model list from the saved endpoint.
- **Built-in lists:** Without an API key, and while an API URL has unsaved edits, `Claude` and `Gemini` return a built-in snapshot of the live lists (`CLAUDE_FALLBACK_MODELS` and `GEMINI_FALLBACK_MODELS` in `src/common/engines/model-capabilities.ts`) without sending a request, so a new user can pick a model and save before the first live fetch. The first entry is the default model. Refresh the snapshot when a provider ships or retires models.
- **Error handling and filtering:** Like all other dynamic providers, `Claude` and `Gemini` throw server errors so `APIModelSelector` displays `<div role="alert">` while still letting users pick any custom model ID. On page-0 `404`/`405`/`501`, `Claude` falls back to `CLAUDE_FALLBACK_MODELS` without overwriting cached capabilities. `Claude` excludes only `retired` models; `Gemini` excludes non-chat modalities and officially deprecated/auto-routed model IDs (keeping non-deprecated `gemini-2.5-flash-lite` available for existing users).

## Raw capability cache and dynamic derivation

Capability caching lives in `src/common/engines/model-cache.ts` and `src/common/engines/model-capabilities.ts` so `sendMessage()` resolves thinking parameters without issuing `/models` requests on the translation hot path (see [Translation latency](./performance.md)).

- **Minimal raw facts only:** Each provider stores a single `{ cacheKey, capabilities }` slot keyed by `${provider}:${normalizedApiUrl}:${fnv1aHash(firstApiKey)}` (no raw API keys, no full model list, no TTL, and no derived `IModelThinkingSpec` fields):
  - **Claude:** `{ maxOutputTokens?, thinking?, effort? }` extracted from `/v1/models`.
  - **Gemini:** `{ thinking?: boolean }` collected across all returned models before dropdown filtering.
- **Dynamic derivation on read:** `getCachedModelCapabilities()` / `getCachedModelCapabilitiesSync()` derive `IModelCapabilities` in memory via `derive*CapabilitiesFromFacts()` (falling back to name heuristics before the first fetch), so future compatibility fixes take effect without clearing cache. Switching API keys or saved URLs atomically overwrites the provider's single slot.
- **Cross-target persistence (never written to `storage.sync` or `config.json`):**
  - **Desktop (Tauri / Electron):** `window.localStorage` (`nextai-model-capability-cache:<provider>`) with synchronous cold hydration and direct `window` `storage` event sync (plus Tauri `configUpdatedEvent` fallback).
  - **Browser extension:** `browser.storage.local` (`model-capability-cache:<provider>`) + `browser.storage.onChanged`.
  - **Userscript:** `GM.getValue` / `GM.setValue` (`__nextai_model_capability_cache_<provider>`).

## Dynamic thinking levels and per-action overrides

- **Open string levels:** `ThinkingLevel` is an open string validated by `/^[a-z][a-z0-9_-]{0,31}$/` (`isThinkingLevel()` in `src/common/engines/interfaces.ts`), allowing new provider effort tiers to appear and sync via [WebDAV settings sync](./webdav-settings-sync.md) without an app update. `clampThinkingLevel()` clamps unsupported levels cleanly during render and request serialization.
- **Safe wire payloads:** Claude 4.7+/5.x models (`isAdaptiveThinkingOnly()`) reject `temperature: 0` and budget thinking, so they always stay in `adaptive` mode and send low effort when thinking is off even if `/v1/models` advertises `types.disabled.supported: true`. Gemini resolves `thinkingLevel` / `thinkingBudget` from cached `thinking` flags and family fallbacks, and filters `part.thought === true` SSE segments.
- **Per-action overrides:** `PerActionModelConfig` and `ActionForm` expose an explicit **Override thinking settings** checkbox and pass `null` clear sentinels through `actionService.update()` so clearing overrides survives Chromium MV3 JSON IPC and WebDAV sync. The per-action model picker never selects a model by itself: an action without a model uses its provider's global model. `Translator.tsx` includes effective thinking state in its in-memory result cache key (`buildTranslationThinkingCacheKey()`).
