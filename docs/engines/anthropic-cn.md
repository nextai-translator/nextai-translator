# Anthropic（`Claude`）引擎说明

[English](./anthropic.md) | [服务商架构总览](../providers-cn.md)

Anthropic（`Claude`）引擎现已支持通过 `GET /v1/models` 动态发现模型与原生能力、借助跨端缓存实现 0 ms 翻译热路径读取、按模型代际动态切换思考参数，并针对旧版 Claude 模型、第三方代理与用户脚本运行时内置了定向兼容补丁。

## 实现位置

核心实现分布在 `src/common/engines/` 下的三个模块：

- `src/common/engines/claude.ts`：实现 `Claude.listModels()`（分页拉取 `/v1/models`、代理回退、接入缓存）与 `Claude.sendMessage()`（能力读取、请求载荷构造、SSE 思考片段过滤与 `[ttft]` 埋点）。
- `src/common/engines/claude-request.ts`：保留版本号解析工具函数（`isAdaptiveThinkingOnly()` 与 `effortForThinkingBudget()`），供能力回退规则与既有调用方复用。
- `src/common/engines/model-capabilities.ts`：实现 `isClaudeRetiredModel()`、`parseAnthropicModelCapabilities()`、`resolveClaudeThinkingSpecFallback()`、`CLAUDE_FALLBACK_MODELS`、`sortThinkingLevels()`、`clampThinkingLevel()`、`formatThinkingLevelLabel()` 与 `resolveActionThinking()`。

## 动态模型发现（`GET /v1/models`）

`Claude.listModels(apiKey, options)` 替换了原先硬编码的 10 个模型列表，改为结合 `src/common/engines/model-cache.ts` 动态拉取并缓存模型目录。

### 请求格式与路径规范化

- **空 API Key：** 未填写或全为空白时直接返回 `[]`，不发起网络请求。
- **地址拼接：** 通过 `normalizeClaudeApiUrl(options?.apiURL?.trim() || settings.claudeAPIURL)` 统一解析地址（空串或纯空白时回退为 `https://api.anthropic.com`）。去除末尾斜杠后，若地址已以 `/v1` 结尾则直接拼 `/models`，否则拼 `/v1/models`（避免代理地址配置为 `https://proxy.example/v1` 时拼出 `/v1/v1/models`）。`listModels()` 与 `sendMessage()` 共用同一默认地址归一化逻辑，保证请求地址与能力缓存键一致。
- **请求头：** 经由 `getUniversalFetch()` 发送 `x-api-key`、`anthropic-version: 2023-06-01` 与 `anthropic-dangerous-direct-browser-access: true`，无需在 `src/browser-extension/manifest.ts` 中新增 `host_permissions`。
- **分页拉取：** 以 `?limit=1000` 请求，根据 `has_more` 与 `after_id` 最多翻页 5 次（`CLAUDE_MAX_MODEL_PAGES = 5`），内置模型 `id` 去重与 `seenLastIds` 死循环防护。
- **用户脚本（Userscript）兼容：** 通过 `typeof resp.ok === 'boolean' ? resp.ok : resp.status >= 200 && resp.status < 300` 判断成功状态，并通过 `safeReadJson()`（`try { return await resp.json() } catch { return undefined }`）解析响应体，兼容 `userscriptFetch` 缺失 `.ok` 属性以及同步返回 `JSON.parse(...)` 的行为。

### 错误处理与代理回退策略

| HTTP 状态 / 条件 | 引擎处理方式 | 是否写入缓存 |
| --- | --- | --- |
| API Key 为空或纯空白 | 直接返回 `[]`，不发请求 | 否 |
| `2xx` 且包含有效 `data` 数组 | 过滤已停服模型、解析能力并返回 `IModel[]` | 是（12 小时 TTL） |
| 首页返回 `404`、`405` 或 `501` | 优雅回退至 `CLAUDE_FALLBACK_MODELS`（10 个带完整能力的精选活跃模型） | 是（12 小时 TTL） |
| `401`、`403`、`429`、`5xx`、后续分页出错或缺少 `data` 数组 | 提取服务端错误信息并抛出异常 | 绝不缓存 |

### 生命周期过滤与自定义模型逃生口

Anthropic 会在模型真正下线前提前标记 `deprecated`，为避免误伤仍可正常调用的模型：

- 当接口返回 `raw.lifecycle` 时，**仅剔除 `lifecycle === 'retired'`** 的已停服模型，`active` 与未停服的 `deprecated` 模型均保留可选（并在 `capabilities.deprecated` 中记录状态）。
- 当代理省略 `lifecycle` 字段时，`isClaudeRetiredModel()` 仅兜底剔除已知停服的旧代 ID（`claude-2*`、`claude-instant-*`、`claude-3-sonnet-*`、`claude-3-opus-*`）。
- 用户始终可通过模型选择器搜索框的 **使用 {{model}}** 或自定义模型名（`CUSTOM_MODEL_ID` / `claudeCustomModelName`）指定任意模型 ID。

## 原生能力解析与开放动态思考档位

当 `/v1/models` 返回 Anthropic 原生 `capabilities` 对象时，`parseAnthropicModelCapabilities()` 优先采信接口返回的实时元数据：

1. **Token 上限：** 提取正整数 `max_input_tokens` 与 `max_tokens`（回退读取 `max_output_tokens`），记为 `maxInputTokens` 与 `maxOutputTokens`。
2. **思考能力判定：**
   - `capabilities.thinking.supported === false` 时标记为非思考模型（`supported: false, mode: 'none'`）。
   - `capabilities.thinking.supported === true` 时，若 `types.adaptive.supported === true`（或 `effort.supported === true` 且 `types.enabled.supported !== true`）则选用 `mode: 'adaptive'`，否则选用 `mode: 'budget'`。
   - 若 `types.disabled.supported` 为布尔值则直接采用，否则回退为 `!isAdaptiveThinkingOnly(id)`。
3. **动态发现 `effort` 档位：** 当 `mode === 'adaptive'` 且 `capabilities.effort?.supported === true` 时，直接遍历 `Object.entries(effort)`（若 `effort.supported === false` 则跳过遍历避免误出幻影档位），剔除 `supported`/`off`/`none`/`auto`，收集所有满足 `isThinkingLevel(key)` 且 `{ supported: true }` 的键，经 `sortThinkingLevels()` 排序输出。未来 Anthropic 新增（如 `minimal`、`ultra`）或删减档位时，设置页和请求载荷会自动增删，无需发版。
4. **不可关闭模型的最低档（`offLevel`）：** 当 `canDisable === false` 时，若支持 `minimal` 则优先使用 `'minimal'`，否则使用 `'low'`。
5. **默认激活档位：** Opus 4.7+ 与 Sonnet 5.5 默认 `'high'`，其余模型默认 `'medium'`，并自动按该模型实际支持的 `levels` 收敛。

## 模型代际与请求协议矩阵

当代理剥离 `capabilities` 字段或首次拉取缓存尚未命中时，`resolveClaudeThinkingSpecFallback()` 按下表进行家族回退。表中 `cap(N)` 表示 `maxOutputTokens ? Math.min(N, maxOutputTokens) : N`。

| 模型代际 | 协议模式 | `canDisable` | 开关 OFF 请求载荷 | 开关 ON 激活 `levels` | 默认档位 | 开关 ON 请求载荷 |
| --- | --- | --- | --- | --- | --- | --- |
| **Claude 5.x 与 Opus 4.7+**（`claude-opus-5-5`、`claude-sonnet-5-5`、`claude-haiku-5-5`、`claude-fable-5*`、`claude-mythos-5*`、`claude-opus-4-7+`） | `adaptive` | `false` | `{ output_config: { effort: 'low' }, max_tokens: cap(16000) }` | `['low', 'medium', 'high', 'xhigh', 'max']` | `'high'`（Opus 4.7+ / Sonnet 5.5）、`'medium'`（Haiku 5.5 等） | `{ thinking: { type: 'adaptive' }, output_config: { effort }, max_tokens: cap(32000 或 64000) }` |
| **Claude 4.6**（`claude-opus-4-6*`、`claude-sonnet-4-6*`，含带日期版本如 `claude-opus-4-6-20260205`） | `adaptive` | `true` | `{ temperature: 0, max_tokens: cap(4096) }` | `['low', 'medium', 'high', 'max']` | `'medium'` | `{ thinking: { type: 'adaptive' }, output_config: { effort }, max_tokens: cap(32000 或 64000) }` |
| **Claude 3.7 – 4.5 与未知自定义网关 ID**（`claude-3-7-sonnet*`、`claude-*-4-*`、`claude-*-4-5*`、`my-claude-deployment`） | `budget` | `true` | `{ temperature: 0, max_tokens: cap(4096) }` | `['low', 'medium', 'high']` | `'medium'` | `{ thinking: { type: 'enabled', budget_tokens }, max_tokens: cap(Math.max(16384, budget + 4096)) }` |
| **Claude 3.5 与 Claude 3**（`claude-3-5-sonnet*`、`claude-3-5-haiku*`、`claude-3-haiku*`、`claude-3-sonnet*`、`claude-3-opus*`） | `none` | `true` | `{ temperature: 0, max_tokens: cap(4096) }` | `[]`（隐藏 UI） | `'medium'` | `{ temperature: 0, max_tokens: cap(4096) }`（省略思考参数） |

在 `adaptive` 模式下，常规档位（`minimal`、`low`、`medium`、`high`）使用 `max_tokens: cap(32000)`，更高档位及未来动态高档位（`xhigh`、`max`、`ultra` 等）统一使用 `max_tokens: cap(64000)`。

## 旧模型与代理兼容补丁说明

由于 Claude 各代际接口参数差异较大，且部分第三方网关会改写模型 ID 或剥离能力字段，引擎将旧协议适配集中收口在引擎与能力解析层的轻量补丁中，不污染统一 UI 交互。

### 1. 旧版预算思考协议补丁（`Claude 3.7`、`Claude 4`、`Claude 4.5`）

这几代支持扩展思考的旧模型不接受 `thinking: { type: 'adaptive' }` 与 `output_config.effort`，必须使用 `thinking: { type: 'enabled', budget_tokens }`。

- **档位到预算映射：** 在 `model-capabilities.ts` 中将 `low / medium / high` 映射为 `5000 / 10000 / 20000` token。若用户此前在新模型上选过 `xhigh` 或 `max`，切回旧模型时会自动向下收敛为 `high`（`20000`）；未知动态档位则回退至 `medium`（`10000`）。
- **低 `maxOutputTokens` 预算安全补丁（`src/common/engines/claude.ts`）：** Anthropic 强制要求 `1024 <= budget_tokens < max_tokens`。若代理或模型上报的 `maxOutputTokens <= 2048`（不足以同时容纳最低 1024 思考预算与输出文本），引擎会自动省略 `thinking`，降级发送 `{ temperature: 0, max_tokens: cap(4096) }`（`[ttft]` 记录为 `thinking=off:budget-cap`）；当 `maxOutputTokens > 2048` 时，按 `budget = Math.max(1024, Math.min(rawBudget, maxOutputTokens - 1024))` 截断预算并同步限制 `max_tokens`，彻底杜绝 `budget_tokens >= max_tokens` 导致的 HTTP 400。

### 2. 非思考旧模型屏蔽补丁（`Claude 3.5` 与 `Claude 3`）

旧版实现会将 `claude-3-5-sonnet`、`claude-3-5-haiku` 落入 `budget` 分支，在开启思考时下发 `thinking: { type: 'enabled' }` 并触发 HTTP 400 报错。

- `resolveClaudeThinkingSpecFallback()` 显式将 `claude-3-5-*`、`claude-3.5-*`、`claude-3-haiku*`、`claude-3-sonnet*` 与 `claude-3-opus*` 判定为 `supported: false, mode: 'none'`。
- 即使全局开启了思考开关或旧调用方传入 `thinkingBudget`，`Claude.sendMessage()` 也会严格发送 `{ temperature: 0, max_tokens: cap(4096) }`，不带任何 `thinking` / `output_config` 字段。
- 设置页隐藏 **启用思考** 与 **思考级别**，翻译窗口同时隐藏 `· Thinking Mode` 徽标。

### 3. Claude 4.6 过渡代际补丁（`opus-4-6`、`sonnet-4-6`）

Claude 4.6 位于旧版 4.5 预算协议与 4.7+/5.x 强制自适应协议之间：

- 开启思考时采用 `adaptive` 协议，支持 `['low', 'medium', 'high', 'max']` 四档（不含 `xhigh`，传入 `xhigh` 自动收敛为 `high`）；关闭思考时仍允许使用 `temperature: 0`（`canDisable: true`）。
- 回退正则 `/^claude-(?:opus|sonnet)-4[.-]6(?=$|[-.@])/i` 同时兼容连字符/点号分隔及带日期后缀快照（如 `claude-opus-4-6-20260205`、`anthropic.claude-sonnet-4.6`），且不会误匹配 `claude-opus-4-60` 这类更高次版本号。

### 4. 强制思考 4.7+ 与 5.x 代际补丁（`isAdaptiveThinkingOnly`）

被 `src/common/engines/claude-request.ts` 中 `isAdaptiveThinkingOnly()` 命中的模型（`opus-4-7+`、`opus/sonnet/haiku 5+`、`fable 5+`、`mythos 5+`）一旦收到 `temperature: 0`、`thinking: { type: 'enabled', budget_tokens }` 或 `thinking: { type: 'disabled' }` 都会返回 HTTP 400。

- 当 **启用思考** 关闭时，引擎省略 `temperature` 和 `thinking`，仅发送 `{ output_config: { effort: spec.offLevel }, max_tokens: cap(16000) }`（当前为 `'low'`，若未来模型支持 `'minimal'` 则优先 `'minimal'`），以最小化首字延迟。
- 设置页会在开关关闭状态下展示提示文案，告知用户该模型始终启用思考且当前已自动降至最低思考强度。

### 5. 旧调用方 `thinkingBudget` 兼容优先级

直接调用 `Claude.sendMessage({ thinkingBudget })` 且未传入 `thinkingEnabled` / `thinkingLevel` 的旧代码与测试仍完全兼容。`Claude.sendMessage()` 的参数解析优先级如下：

1. `req.thinkingEnabled`（搭配 `req.thinkingLevel ?? settings.claudeThinkingLevel ?? spec.defaultLevel`）—— 由 `src/common/translate.ts` 使用。当动作与全局均未显式设置思考级别时，`translate.ts` 会传入 `undefined`，交由引擎按模型原生 `spec.defaultLevel` 决定（例如 `claude-opus-5-5` 为 `'high'`，`claude-haiku-5-5` 为 `'medium'`），与设置页展示保持一致。
2. `req.thinkingBudget` —— 视为 `thinkingEnabled = req.thinkingBudget > 0`；在 `adaptive` 模型上通过 `effortForThinkingBudget()` 转为 `low/medium/high`，在 `budget` 模型上直接沿用该预算值。
3. `settings.claudeThinking` 与 `settings.claudeThinkingLevel ?? spec.defaultLevel`。

### 6. 网关前缀与无版本号自定义部署兜底

- `normalizeModelId()` 会剥离 `models/`、`anthropic.`、`anthropic/` 前缀（例如 AWS Bedrock 的 `anthropic.claude-haiku-5-5` 或代理的 `anthropic/claude-opus-4.7`），版本匹配同时支持 `-` 和 `.` 分隔符。
- 无法识别版本号的自定义部署别名（例如 `my-claude-deployment`）会判定 `isAdaptiveThinkingOnly() === false`，保守回退到传统 `budget` 模式（`canDisable: true`），保持与历史版本一致的请求体结构。

### 7. SSE 思考块过滤与 `[ttft]` 性能埋点

- 流式解析期间，`Claude.sendMessage()` 自动忽略 `thinking_delta`、`signature_delta` 与空的 `text_delta` 分片，确保仅在收到首个可见文本时触发 `markPerf('first-token')` 与 `onMessage`。
- 在 `markPerf('request')` 之前记录 `setPerfMeta('model', model)` 与 `setPerfMeta('thinking', perfThinking)`，取值包括 `unsupported`、`off`、`off:<offLevel>`、`off:budget-cap`、`adaptive:<effort>` 与 `budget:<level>`，排查延迟方法详见 [翻译延迟追踪](../performance.md)。

## 设置页、单操作覆盖与同步兼容性

- **存储键向后兼容：** 全局 Claude 思考配置继续绑定到既有键 `settings.claudeThinking` 与 `settings.claudeThinkingLevel`（已在 `src/common/webdav-merge.ts` 中同步），既无损保留老用户配置，又移除旧版独立的 **启用扩展思考** 区块并在选中 Claude 时隐藏底部重复的 `thinkingEnabled` 复选框。
- **自定义 URL 防抖：** 修改 **API URL**（`claudeAPIURL`）时，仅在输入合法 `http(s)://` 地址并防抖 300 ms 后才重新拉取 `/v1/models`；点击 **刷新模型列表** 则立即携带 `forceRefresh: true` 刷新。
- **单操作覆盖：** **设置 → 操作模型**（`PerActionModelConfig`）与自定义操作表单（`src/common/components/ActionForm.tsx`）均提供 **覆盖思考设置** 开关，空模型自动回退解析全局 Claude 模型（`CUSTOM_MODEL_ID` → `claudeCustomModelName`），并在清空覆盖项时下发 `null` 清空哨兵以可靠穿透 Chromium MV3 IPC 与 WebDAV 同步。
