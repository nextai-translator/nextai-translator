# 服务商动态模型发现与思考级别架构

[English](./providers.md)

本文档概述当前面向 **Anthropic（`Claude`）** 与 **Google（`Gemini`）** 启用的动态模型发现、原始能力缓存、开放思考级别及单操作覆盖机制。其余服务商的模型列表、配置界面与请求体均保持原样不变。

## 模型发现与已保存 URL 安全策略

- **`IEngine.listModels(apiKey)`：** 保持全服务商统一的单参数签名。`Claude`（`GET /v1/models`）与 `Gemini`（`GET /v1beta/models`）始终只从已保存设置（`getSettings()`）读取 API 地址，绝不使用输入中的未保存 URL，并通过 `dedupeInFlightModels()` 对并发拉取做在途去重。
- **设置页交互：** 编辑 Claude 或 Gemini 的 **API URL** 时，输入过程与失焦均不发请求。URL 存在未保存修改期间，表单中的 API Key 既不会发往已保存端点，也不会在失焦时保存，确保 Key 与 URL 始终成对保存、成对使用。点击 **保存** 生效新地址后清理旧端点的内存模型元数据，并自动从已保存端点重新拉取模型列表。
- **内置列表：** 未填写 API Key 或 API URL 存在未保存修改时，`Claude` 与 `Gemini` 不发请求，直接返回内置的模型列表快照（`src/common/engines/model-capabilities.ts` 中的 `CLAUDE_FALLBACK_MODELS` 与 `GEMINI_FALLBACK_MODELS`），新用户在首次拉取前即可选择模型并保存。列表首项即默认模型；服务商上线或下线模型时需同步更新快照。
- **错误处理与过滤：** 与其余动态服务商一致，拉取失败时抛出服务端错误交由 `APIModelSelector` 渲染 `<div role="alert">`，同时保留手动输入自定义模型 ID 的能力。仅在 `Claude` 首页遇到 `404`/`405`/`501` 时回退 `CLAUDE_FALLBACK_MODELS`（且不覆写能力缓存）。`Claude` 仅剔除 `retired` 模型；`Gemini` 仅按模态与官方已弃用/自动路由的模型 ID 过滤（保留官方未弃用的 `gemini-2.5-flash-lite` 供老用户直接选择）。

## 最小原始能力缓存与动态推导

能力缓存位于 `src/common/engines/model-cache.ts` 与 `src/common/engines/model-capabilities.ts`，保证翻译热路径（`sendMessage()`）零 `/models` 网络请求（参见 [翻译延迟追踪](./performance.md)）。

- **仅存最小原始事实：** 每个服务商仅维护单个 `{ cacheKey, capabilities }` 槽位，键格式为 `${provider}:${normalizedApiUrl}:${fnv1aHash(firstApiKey)}`（不存明文 Key、不存模型列表、无硬过期 TTL、不落盘业务推导结论）：
  - **Claude：** 从 `/v1/models` 提取的 `{ maxOutputTokens?, thinking?, effort? }`。
  - **Gemini：** 在下拉过滤前跨全量模型采集的 `{ thinking?: boolean }`。
- **读取期动态推导：** `getCachedModelCapabilities()` / `getCachedModelCapabilitiesSync()` 每次读取在内存中通过 `derive*CapabilitiesFromFacts()` 实时推导 `IModelCapabilities`（首次拉取前按名称规则回退），后续调整兼容规则无需清缓存即可生效。切换 Key 或已保存 URL 时直接原子覆写单槽位。
- **跨端持久化（绝不写入 `storage.sync` 或 `config.json`）：**
  - **桌面端（Tauri / Electron）：** 存入 `window.localStorage`（`nextai-model-capability-cache:<provider>`），支持冷启动同步读取及 `window` `storage` 事件即时跨窗口同步（辅以 Tauri `configUpdatedEvent` 兜底）。
  - **浏览器扩展：** 存入 `browser.storage.local`（`model-capability-cache:<provider>`）并监听 `browser.storage.onChanged`。
  - **用户脚本：** 使用 `GM.getValue` / `GM.setValue`（`__nextai_model_capability_cache_<provider>`）。

## 开放思考档位与单操作覆盖

- **开放字符串档位：** `ThinkingLevel` 为开放字符串，经 `/^[a-z][a-z0-9_-]{0,31}$/`（`src/common/engines/interfaces.ts` 中的 `isThinkingLevel()`）校验，新增档位无需发版即可展示并参与 [WebDAV 设置同步](./webdav-settings-sync.md)；跨模型切换时由 `clampThinkingLevel()` 自动收敛。
- **安全请求载荷：** Claude 4.7+/5.x 模型（`isAdaptiveThinkingOnly()`）拒绝 `temperature: 0` 与预算式思考，因此即便 `/v1/models` 返回 `types.disabled.supported: true`，也始终保持 `adaptive` 模式并在关闭思考时下发最低 effort；Gemini 基于缓存的 `thinking` 标志与家族回退构造 `thinkingLevel` / `thinkingBudget`，并在流式解析中过滤 `part.thought === true` 思考片段。
- **单操作覆盖：** `PerActionModelConfig` 与 `ActionForm` 提供显式的 **覆盖思考设置** 复选框，清空覆盖时经 `actionService.update()` 传递 `null` 哨兵以兼容 Chromium MV3 JSON IPC 与 WebDAV 同步；单操作的模型选择器不会自动选中模型，未指定模型的操作沿用其服务商的全局模型；`Translator.tsx` 通过 `buildTranslationThinkingCacheKey()` 将生效思考状态纳入结果缓存键。
