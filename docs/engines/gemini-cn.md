# Google（`Gemini`）引擎说明

[English](./gemini.md) | [服务商架构总览](../providers-cn.md)

Google（`Gemini`）引擎现已支持通过 `GET /v1beta/models` 动态发现活跃对话模型与思考能力、借助跨端共享缓存实现 0 ms 翻译热路径读取、自动剔除非聊天与废弃/静默路由模型、按模型代际动态切换 `thinkingLevel` 与旧版 `thinkingBudget` 参数、过滤流式 `part.thought === true` 思考分片，并完整上报 `[ttft]` 延迟埋点。

## 实现位置

核心逻辑位于 `src/common/engines/` 下的两个模块：

- `src/common/engines/gemini.ts`：实现 `Gemini.listModels()`（`nextPageToken` 分页拉取、非聊天与废弃过滤、接入共享缓存）、`Gemini.sendMessage()`（0 ms 能力查询、`thinkingConfig` 构造、多 part 思考片段过滤与 `[ttft]` 埋点）以及 `resolveGeminiThinkingConfig()`。
- `src/common/engines/model-capabilities.ts`：实现 `isGeminiChatModel()`、`isGeminiDeprecatedModel()`、`parseGeminiModelCapabilities()`、`resolveGeminiThinkingSpecFallback()`、`clampThinkingLevel()`、`resolveActionThinking()` 与 `buildTranslationThinkingCacheKey()`。

## 动态模型发现（`GET /v1beta/models`）

`Gemini.listModels(apiKey, options)` 移除了旧版独立的 `gemini-model-capabilities` 存储逻辑，全面接入共享缓存 `src/common/engines/model-cache.ts`。

### 请求格式、分页与路径规范化

- **空 API Key：** 未填写或全为空白时直接返回 `[]`，不发起网络请求。
- **地址拼接：** 通过 `normalizeGeminiApiUrl(options?.apiURL?.trim() || settings.geminiAPIURL)` 统一解析地址（默认 `https://generativelanguage.googleapis.com`）。去除末尾斜杠后，若地址已以 `/v1beta` 结尾则直接使用，否则自动拼接 `/v1beta`（防止自定义代理地址拼出 `/v1beta/v1beta/models`）。`listModels()` 与 `sendMessage()` 共用同一归一逻辑，保证缓存键 100% 对齐。
- **分页拉取：** 以 `?key=<apiKey>&pageSize=1000` 请求并沿 `nextPageToken` 最多翻页 10 次（`GEMINI_MAX_MODEL_PAGES = 10`），内置模型 ID 去重与 `seenPageTokens` 死循环防护。
- **用户脚本（Userscript）兼容：** 通过 `typeof resp.ok === 'boolean' ? resp.ok : resp.status >= 200 && resp.status < 300` 判断请求状态，并经由 `safeReadJson()`（`try { return await resp.json() } catch { return undefined }`）解析响应体，兼容 `userscriptFetch` 缺失 `.ok` 及同步返回 `resp.json()` 的行为。
- **展示元数据：** 使用 `normalizeModelId()` 剥离 `models/` 前缀作为 `IModel.id`，保留官方 `displayName` 用于界面模型标签展示（缺失时回退为 `id`），并保留 `description` 供悬停提示与模型详情展示。

### 错误处理与缓存策略

| HTTP 状态 / 条件 | 引擎处理方式 | 是否写入缓存 |
| --- | --- | --- |
| API Key 为空或纯空白 | 直接返回 `[]`，不发请求 | 否 |
| `2xx` 且为包含 `models` 数组的合法 JSON 对象 | 过滤非聊天与废弃/受限模型、解析能力并返回 `IModel[]` | 是（12 小时 TTL） |
| `2xx` 且合法 JSON 对象省略 `models`（空 protobuf 响应） | 结束分页并返回已累计的 `IModel[]` | 是（12 小时 TTL） |
| `2xx` 但响应体非合法 JSON / HTML（误配代理或认证门户） | 抛出 `Failed to fetch Gemini models: <status> <statusText>` | 绝不缓存 |
| 非 `2xx`（`400`、`401`、`403`、`429`、`5xx` 等） | 提取服务端 `error.message`（或状态码回退文案）并抛出 | 绝不缓存 |

### 非聊天与废弃模型过滤规则

与 Anthropic 不同（Anthropic 在停服 `lifecycle === 'retired'` 前仍保留已公告的 `deprecated` 模型），Gemini 会将废弃端点静默自动路由（auto-route）至替代模型，并对新账号封禁旧版 2.5 系列端点。因此 `Gemini.listModels()` 采用严格过滤策略，同时保留自定义输入逃生口：

1. **非聊天过滤（`isGeminiChatModel`）：**
   - 当 `supportedGenerationMethods` 为数组时，要求包含 `'generateContent'`。
   - 剔除不适用于文本翻译/分析场景的专用模态或特化变体：`nano-banana`、`imagen`、`-image`、`image-generation`、`-tts`、`live`（`-live`）、`veo`、`lyria`、`native-audio`、`embedding`、`aqa`、`robotics`、`computer-use`、`deep-research`、`omni`、`genie`（实时交互世界模型）、`transcribe`（语音转写 STT）、`antigravity`（托管沙盒 Agent）、`decision`（Decisions API 分类打分模型）以及 `-customtools`（自定义工具调用重复变体）。
   - 刻意保留活跃开源对话模型（`gemma-4-*`、`gemma-3-*`）。
2. **全量废弃与新用户受限模型过滤（`isGeminiDeprecatedModel`）：**
   - 剔除旧代、自动路由、已停服预览版及新用户 404 受限的 2.5 端点：`gemini-1.*`、`gemini-2.0-*`、`gemini-2.5-*`（含 `gemini-2.5-flash-lite`，新账号直接返回 HTTP 404）、`gemini-3-pro-preview`、`gemini-3.1-flash-lite-preview`、`gemini-3.5-flash`（静默路由至 `gemini-3.6-flash`；保留活跃的 `gemini-3.5-flash-lite`）、`gemini-3.7-flash`、`gemini-4-argon`、`gemini-exp-*`、`gemma-2-*` 以及无版本号 `gemini-pro` / `gemini-pro-vision` / `gemini-ultra`（显式保留活跃别名 `gemini-flash-latest`、`gemini-flash-lite-latest`、`gemini-pro-latest`）。
   - 同步检查 `description` 中的 `deprecated` / `discontinued` 标记：先剥离否定/替代引述短语（如 `"Replacement for the deprecated ..."`、`"Replaces the deprecated ..."`）再检测，既不误杀新替代模型，又能准确剔除 `"Deprecated. Replaces the deprecated ..."` 类混合描述。
3. **自定义模型逃生口：** 具备历史 2.5 调用权限的老账号或需要指定特殊 ID 的用户，始终可通过模型选择器搜索框的 **使用 {{model}}** 手动指定，且当前已选模型会在设置页经由 `currentOption` 持续可见。

## 原生能力解析与代理回退

Google 官方 `/v1beta/models` 会在支持思考的模型上返回 `thinking: true`，在非思考模型上省略 `thinking` 字段；而第三方 Gemini 代理往往在所有条目上都省略 `thinking`。

`parseGeminiModelCapabilities(raw, { apiReportsThinking })` 自动区分这两种场景：

- 跨全部翻页统一计算一次 `apiReportsThinking = rawModels.some((m) => typeof m?.thinking === 'boolean')`。
- 若 `raw.thinking === false`，或 `apiReportsThinking === true && raw.thinking !== true`（官方接口对非思考模型省略了 `thinking`），直接判定为 `supported: false, mode: 'none'`。
- 其余情况（`raw.thinking === true`，或代理全部省略 `thinking` 字段）交由 `resolveGeminiThinkingSpecFallback(raw.name)` 按模型家族解析，兼顾代理可用性与 `gemma-3-*` 非思考识别。
- 提取正整数 `inputTokenLimit` 与 `outputTokenLimit`，记录为 `maxInputTokens` 与 `maxOutputTokens`。

## 模型代际与请求协议矩阵

`resolveGeminiThinkingSpecFallback()` 与 `buildGeminiThinkingConfig()` 按下表生成 `generationConfig.thinkingConfig`：

| 模型代际 | 协议模式 | `canDisable` | 开关 OFF 请求载荷 | 开关 ON 激活 `levels` | 默认档位 | 开关 ON 请求载荷 |
| --- | --- | --- | --- | --- | --- | --- |
| **Gemini 4 Neon 与 Hydrogen**（`gemini-4-neon*`、`gemini-4-hydrogen*`） | `level` | `false` | `{ thinkingLevel: 'low' }` | `['low', 'medium', 'high', 'xhigh']` | `'high'` | `{ thinkingLevel: clamped }` |
| **Gemini 4 Carbon 及其他 Gemini 4**（`gemini-4-carbon*`、手动 `gemini-4-argon*`） | `level` | `false` | `{ thinkingLevel: 'low' }` | `['low', 'medium', 'high']` | `'medium'` | `{ thinkingLevel: clamped }` |
| **Gemini 3.8 / 3.7 Flash、3.1 Pro、`flash-latest`、`pro-latest` 及未来 `major >= 3`**（`gemini-3.8-flash*`、手动 `gemini-3.7-flash*`、`gemini-3.1-pro-preview*`、`gemini-flash-latest`、`gemini-pro-latest`） | `level` | `false` | `{ thinkingLevel: 'low' }` | `['low', 'medium', 'high']` | `'high'`（`3.1-pro`）、`'medium'`（其余） | `{ thinkingLevel: clamped }` |
| **支持 `minimal` 的 3.x Flash / Flash-Lite / Robotics ER 2**（`gemini-3.6-flash*`、手动 `gemini-3.5-flash*`、`gemini-3.5-flash-lite*`、`gemini-3.1-flash-lite*`、`gemini-3-flash-preview*`、`gemini-flash-lite-latest`、`robotics-er-2*`） | `level` | `false` | `{ thinkingLevel: 'minimal' }` | `['low', 'medium', 'high']` | `'high'`（`3-flash-preview`、`robotics-er-2`）、`'medium'`（其余） | `{ thinkingLevel: clamped }` |
| **Gemini 3 Pro Preview**（手动 `gemini-3-pro-preview*`） | `level` | `false` | `{ thinkingLevel: 'low' }` | `['low', 'high']` | `'high'` | `{ thinkingLevel: clamped }` |
| **Gemma 4**（`gemma-4*`，如 `gemma-4-26b-a4b-it`、`gemma-4-31b-it`） | `level` | `false` | `{ thinkingLevel: 'minimal' }` | `['high']`（仅开关，隐藏档位选择器） | `'high'` | `{ thinkingLevel: 'high' }` |
| **Gemini 2.5 Flash 与 Flash-Lite**（手动 `gemini-2.5-flash*`、`gemini-2.5-flash-lite*`） | `budget` | `true` | `{ thinkingBudget: 0 }` | `['low', 'medium', 'high']` | `'medium'` | `{ thinkingBudget: 1024 \| 8192 \| 24576 }` |
| **Gemini 2.5 Pro**（手动 `gemini-2.5-pro*`） | `budget` | `false` | `{ thinkingBudget: 128 }` | `['low', 'medium', 'high']` | `'medium'` | `{ thinkingBudget: 1024 \| 8192 \| 24576 }` |
| **非思考与未分类模型**（API `thinking: false`、`gemma-3-*`、`gemini-2.0-*`、`gemini-1.*`、非思考模态、未知家族） | `none` | `true` | 省略 `thinkingConfig` | `[]`（隐藏 UI） | `'medium'` | 省略 `thinkingConfig` |

在不同档位集合的模型之间切换时（例如 `gemini-4-neon` 选 `'xhigh'` 后切到 `gemini-4-carbon`，或选 `'medium'` 后手动切到 `gemini-3-pro-preview`），`clampThinkingLevel()` 会自动向下就近收敛到目标模型支持的档位（分别为 `'high'` 与 `'low'`），彻底避免发送非法档位导致 HTTP 400。

## 旧模型与兼容补丁说明

### 1. 旧版 Gemini 2.5 预算协议与新用户 404 防护

- **默认列表剔除：** Google 已对全部 2.5 系列模型（`gemini-2.5-flash-lite`、`gemini-2.5-flash`、`gemini-2.5-pro`）实施历史调用准入限制，新账号即使在 `/v1beta/models` 中看到 `gemini-2.5-flash-lite`，实际请求仍会返回 HTTP 404。通过 `^gemini-2\.5(?=$|[-.])` 将其移出默认下拉列表可避免新用户踩坑。
- **手动回退补丁：** 拥有历史 2.5 权限的老账号仍可通过 **使用 {{model}}** 手动指定任意 `gemini-2.5-*` 模型；`resolveGeminiThinkingSpecFallback()` 将界面档位映射为 `{ low: 1024, medium: 8192, high: 24576 }`，关闭 `2.5-flash*` 时发送 `thinkingBudget: 0`，关闭 `2.5-pro*` 时发送官方允许的最低预算 `thinkingBudget: 128`（而非触发 400 的 `0`）。

### 2. `minimal` 档位防 400 保护（`3.8+` / `Pro` / `Gemini 4` vs `3.6` / `3.5` / `Flash-Lite` / `Robotics ER 2` / `Gemma 4`）

- 向 `gemini-4-*`、`gemini-3.8-flash` 或 `*-pro*` 发送 `thinkingLevel: 'minimal'` 会触发 HTTP 400。回退规则严格限定仅已验证支持的家族（`gemini-3.6-flash*`、手动 `gemini-3.5-flash*`、`gemini-3.5-flash-lite*`、`gemini-3.1-flash-lite*`、`gemini-3-flash*`、`gemini-flash-lite-latest`、`robotics-er-2*` 与 `gemma-4*`）在关闭态使用 `'minimal'`，其余 `gemini-4-*`、`gemini-3.8-flash*`、`*-pro*` 及未来 `major >= 3` 一律保守发送 `'low'`。
- 手动输入 `gemini-3.1-pro-preview-customtools` 时，因 `-customtools` 未纳入非思考模态黑名单，仍可正确继承 `gemini-3.1-pro` 的思考规格。

### 3. Gemma 4 单开关交互与多 `parts` / `part.thought` 流式过滤

- Gemma 4 仅支持开关式思考（关 `minimal` / 开 `high`）。由于 `spec.levels` 长度为 1（`['high']`），设置页与操作表单会自动隐藏多余的 **思考级别** 分段控件，仅展示 **启用思考** 开关。
- 流式解析期间，`Gemini.sendMessage()` 遍历 `candidate.content?.parts` 的全部元素，跳过所有 `part.thought === true` 与空/非字符串 `text`（含 `thoughtSignature` 片段），合并同一 chunk 内所有可见文本片段，并仅在首个可见非思考文本到达时触发 `markPerf('first-token')`。这既避免了 Gemma 4 与 Gemini 思考摘要泄漏进译文，又能通过 `first-byte -> first-token` 精确度量流式思考耗时。

### 4. `models/` 前缀归一与历史单操作脏数据隔离

- `normalizeModelId()` 会在缓存查询和 `:streamGenerateContent` URL 拼接前剥离 `models/` 前缀，避免用户手动粘贴完整资源名时拼出 `/v1beta/models/models/...` 或导致缓存未命中。
- `src/common/translate.ts`、`Settings.tsx`、`ActionForm.tsx` 与 `Translator.tsx` 统一经由 `resolveActionThinking(action, 'Gemini')` 忽略旧版遗留的 `{ thinking: false, thinkingLevel: <defined> }` 脏记录（回退继承全局设置），同时将显式 `{ thinking: false }`（不含 `thinkingLevel`）准确识别为单操作关闭覆盖。

### 5. `[ttft]` 性能埋点与翻译缓存键一致性

- 在 `markPerf('request')` 之前，`Gemini.sendMessage()` 记录 `setPerfMeta('model', model)` 与 `setPerfMeta('thinking', perfThinking)`，取值涵盖 `unsupported`、`off`、`off:minimal`、`off:low`、`level:<tier>` 与 `budget:<tier>`。注意 Gemini 在未开启 `includeThoughts` 时思考耗时主要体现在 `dispatch -> headers`（`rust.send`），而 Gemma 4 的思考流耗时则体现在 `first-byte -> first-token`，详见 [翻译延迟追踪](../performance.md)。
- `Translator.tsx` 通过 `settingsRef` 读取最新设置，并将生效服务商、归一后的模型 ID 及 `buildTranslationThinkingCacheKey()` 拼入内存 LRU `cachedKey`，确保切换 **启用思考** 或更改 `geminiThinkingLevel` 后不会错误命中旧档位的 `cache-hit` 结果。

## 设置页、单操作覆盖与同步兼容性

- **设置键设计：** Gemini 全局开关复用 `settings.thinkingEnabled`（在 `Settings.tsx` 中复用同一个 `<FormItem name='thinkingEnabled'>`，避免 `rc-field-form` 重复注册同名字段），档位保存于可跨设备同步的 `settings.geminiThinkingLevel?: ThinkingLevel`（由 `src/common/settings-schema.ts` 的 `isThinkingLevel()` 校验并加入 `src/common/webdav-merge.ts`）。
- **自定义 URL 防抖：** 修改 **API URL**（`geminiAPIURL`）时按 300 ms 防抖刷新 `/v1beta/models` 并在地址非法时暂停拉取；点击 **刷新模型列表** 则立即携带 `forceRefresh: true` 跳过缓存刷新。
- **单操作覆盖：** **设置 → 操作模型**（`PerActionModelConfig`）与自定义操作表单（`src/common/components/ActionForm.tsx`）均支持 Gemini 的 **覆盖思考设置**，空模型自动回退至 `settings.geminiAPIModel`，未选档位时按各模型原生 `spec.defaultLevel` 展示与保存（例如 `gemini-4-neon` 为 `'high'`、`gemini-4-carbon` 为 `'medium'`），清空覆盖项时发送 `null` 清理哨兵以可靠兼容 Chromium MV3 IPC 与 WebDAV 同步。
