# 服务商动态模型发现、缓存与思考级别架构

[English](./providers.md)

本文档说明 NextAI Translator 引入的服务商动态模型发现、跨端能力缓存、开放动态思考档位以及单操作（Per-Action）覆盖机制。整套设计通过最小化、向后兼容的方式扩展高层引擎接口，便于后续按服务商逐步接入，同时将当前改动风险严格锁定在已启用的服务商范围内。

> [!NOTE]
> **当前启用范围：** 目前已对 **Anthropic（`Claude`）** 与 **Google（`Gemini`）** 启用了这套新架构。其余 15 家服务商（`OpenAI`、`MiniMax`、`DeepSeek`、`Ollama`、`Groq`、`Azure`、`Cohere`、`OpenRouter`、`LiteLLM`、`Moonshot`、`Cerebras`、`TeamoRouter`、`ChatGPT`、`Kimi`、`ChatGLM`）的模型列表、思考配置界面和请求参数均保持原样不变。

## 服务商接入状态

下表列出当前已接入动态能力管线的服务商及其详细引擎文档入口。

| 服务商 | 动态模型列表与缓存 | 按模型动态思考档位 | 详细文档 |
| --- | --- | --- | --- |
| **Anthropic（`Claude`）** | 已启用（`GET /v1/models`、12 小时缓存、代理回退） | 已启用（原生能力发现 + 家族规则回退） | [Anthropic（Claude）引擎文档](./engines/anthropic-cn.md) |
| **Google（`Gemini`）** | 已启用（`GET /v1beta/models`、分页拉取、12 小时缓存、非聊天与废弃/2.5 过滤） | 已启用（原生 `thinking` 标志 + 家族规则回退、`thinkingLevel` / `thinkingBudget`） | [Google（Gemini）引擎文档](./engines/gemini-cn.md) |
| **其余 15 家服务商** | 保持原样 | 保持原样 | 参见 `docs/` 下原有服务商说明 |

## 共享引擎契约

高层接口位于 `src/common/engines/interfaces.ts` 与 `src/common/engines/abstract-engine.ts`，所有新增字段与参数均为可选，未改动的引擎无需任何修改即可兼容。

- **`IModel.capabilities`（`IModelCapabilities`）：** 记录从接口或回退规则解析出的模型元数据，包含 `chat`、`deprecated`、`retired`、`maxInputTokens`、`maxOutputTokens` 以及 `thinking`（`IModelThinkingSpec`）。
- **`IModelThinkingSpec`：** 描述模型是否支持思考（`supported`）、协议模式（`mode`：`'none' | 'level' | 'effort' | 'budget' | 'adaptive'`）、是否允许关闭思考（`canDisable`）、开关关闭时下发的最低安全协议值（`offLevel`：`'off' | 'none' | 'minimal' | 'low'`）、开关开启后展示的激活档位列表（`levels`）、默认激活档位（`defaultLevel`）以及可选的旧版预算映射表（`budgetMap`）。
- **`IListModelsOptions`：** `IEngine.listModels(apiKey, options?)` 的可选第二参数，包含 `{ forceRefresh?, apiURL?, noModelsAPISupport? }`，用于手动强制刷新缓存或基于未保存的自定义 API URL 拉取模型列表。
- **`IMessageRequest`：** 新增可选的 `thinkingEnabled?: boolean` 与 `thinkingLevel?: ThinkingLevel`，同时保留 `thinkingBudget?: number` 以兼容旧调用方和单元测试。

## 开放动态思考档位机制

项目不再在 `src/common/constants.ts` 中维护封闭的静态档位白名单，而是采用开放字符串模型，以便服务商未来新增或下线档位时无需重新发版即可自动适配。

- **类型与格式校验（`src/common/engines/interfaces.ts`）：** `ThinkingLevel` 定义为开放的 `string` 类型，并搭配 `KnownThinkingLevel`（`'minimal' | 'low' | 'medium' | 'high' | 'xhigh' | 'max'`）提供排序、翻译和降级元数据。`isThinkingLevel()` 使用 `/^[a-z][a-z0-9_-]{0,31}$/` 格式校验，并在 `src/common/settings-schema.ts` 与 `src/common/webdav-action-settings.ts` 中共同复用，保障动态新档位可正常持久化与 WebDAV 同步。
- **动态排序（`src/common/engines/model-capabilities.ts` 中的 `sortThinkingLevels`）：** 自动去重并剔除非激活控制键（`supported`、`off`、`none`、`auto`）；已知档位按 `minimal` 到 `max` 的固定顺序排列，API 新发现的未知档位（例如 `ultra`）按返回顺序排在后面。
- **原型安全标签格式化（`formatThinkingLevelLabel`）：** 使用 `switch` 语句（避免普通对象索引被 `constructor` 等原型属性命中）将已知档位映射为本地化文案（**极低**、**低**、**中**、**高**、**超高**、**最高**），未知动态档位自动格式化为首字母大写文本（例如 `ultra` 展示为 `Ultra`，`super_high` 展示为 `Super high`）。
- **跨模型降级（`clampThinkingLevel`）：** 当目标模型支持当前档位时原样保留（包含动态新档位）；不支持时，已知档位优先向下就近收敛到最邻近支持档位（无更低档位则取最低支持档位），未知动态档位直接回退至 `spec.defaultLevel`。设置页仅在渲染期纯计算展示值，不会在挂载时写回表单导致脏状态或阻断 WebDAV 同步刷新。

## 跨端零热路径延迟模型缓存

模型目录与能力缓存位于 `src/common/engines/model-cache.ts`，核心目标是保证翻译热路径的首字延迟（`[ttft]`）不增加网络或磁盘抖动，详见 [翻译延迟追踪（`[ttft]`）](./performance.md)。

- **缓存键隐私保护：** 缓存键格式为 `${provider}:${normalizedApiUrl}:${fnv1aHash(firstNormalizedApiKey)}`。系统只对规范化后的首个非空逗号分隔 API Key 计算 32 位 FNV-1a 不可逆哈希，绝不在本地缓存中落盘原始 API Key。
- **翻译热路径零网络请求：** `sendMessage()` 调用 `getCachedModelCapabilities()`，优先同步读取内存 `Map`（0 ms）；冷启动时最多读取一次持久化存储；持久层未命中时写入 5 秒短时负缓存（`NEGATIVE_CACHE_TTL_MS`），避免高频翻译重复读盘，且**绝不**在翻译过程中发起 `/models` 网络请求。
- **TTL、单飞去重与并发保护：** 缓存有效期为 12 小时（`MODEL_CACHE_TTL_MS`）；并发 `listModels()` 请求自动合并为单一在途 Promise（`inFlight`）；手动刷新（`forceRefresh: true`）跳过缓存；请求报错绝不写入缓存；冷存储回填时检查时间戳，防止较旧的冷读覆盖并发完成的 `forceRefresh` 新数据。
- **跨端持久化方案（绝不写入 `storage.sync` 或 `config.json`）：**
  - **浏览器扩展（Chromium / Firefox）：** 存入 `browser.storage.local` 的 `model-catalog-cache:v1` 键，并监听 `browser.storage.onChanged`（`areaName === 'local'`），在设置页、弹窗、后台 Service Worker 和内容脚本之间即时同步内存缓存。
  - **桌面端应用（Tauri / Electron）：** 懒加载 Dexie `LocalDB` v7 新增的 `modelCache` 表（`src/common/internal-services/db.ts`）。写入时同步更新 `localStorage` 时间戳键 `nextai-model-cache-rev`，并监听 `window` 的 `storage` 事件与 Tauri 的 `configUpdatedEvent`，确保在设置窗口点击 **刷新模型列表** 后（即使尚未点击保存）翻译窗口的内存缓存立刻失效。
  - **用户脚本（Userscript）：** 存入独立键 `__nextai_model_catalog_cache_v1`（通过 `GM.getValue` / `GM.setValue`）。
  - **单测与兜底环境：** 平台存储不可用时安全降级为纯内存 `Map`。

## 统一思考交互与单操作覆盖

对于已启用的服务商（当前为 **Claude** 与 **Gemini**），设置页、自定义操作表单和翻译窗口遵循同一套交互规则。

1. **全局设置（`src/common/components/Settings.tsx`）：**
   - `APIModelSelector` 使用差值引用跟踪手动刷新（点击刷新一次不会永久锁死 `forceRefresh`），对自定义 API URL 输入做 300 ms 防抖（手动点刷新立即生效），并通过 `onModelsLoaded` 回调将模型能力同步给思考配置区。
   - 非思考模型（`spec.supported === false`）同时隐藏 **启用思考** 开关与 **思考级别** 选择器。
   - 无法关闭思考的模型（`spec.canDisable === false`）在开关关闭时展示说明文案，提示此时将使用最低思考强度。
   - 开启 **启用思考** 后，**思考级别** 仅展示该模型原生支持的激活档位（不额外提供 `服务商默认` / `auto` 选项）；若模型仅有单个激活档位，则隐藏冗余选择器。
2. **单操作覆盖（`PerActionModelConfig` 与 `src/common/components/ActionForm.tsx`）：**
   - 引入显式的 **覆盖思考设置** 复选框，严格区分「继承全局思考设置」与「针对该操作显式关闭思考」。
   - 为解决 Chromium MV3 中 `chrome.runtime.sendMessage` JSON 序列化会剥离 `undefined` 键的问题，`IUpdateActionOption`（`src/common/internal-services/action.ts`）在 `provider`、`apiModel`、`thinking`、`thinkingLevel` 上接受 `null` 作为清空哨兵。`actionInternalService.update()` 仅遍历 `Object.entries(opt)`，将 `null` / `undefined` 字段从记录中删除后再通过 `put()` 落盘（不会影响 `{ idx }` 排序等局部更新）；`actionInternalService.create()` 将可选字段中的 `null` 归一化为 `undefined`，保障 [WebDAV 设置同步](./webdav-settings-sync.md) 校验严格合法。
3. **翻译窗口徽标与结果缓存（`src/common/components/Translator.tsx`）：**
   - 仅当实际生效的服务商与模型支持思考，且生效思考开关（单操作覆盖优先于全局设置）为开启状态时，才显示 `· Thinking Mode`。
   - 通过 `settingsRef` 读取最新设置，并将生效服务商、归一后的模型 ID 与 `buildTranslationThinkingCacheKey()` 拼入内存 LRU `cachedKey`，防止切换思考开关或思考档位后错误命中旧缓存（`cache-hit`）。

## 引擎与相关文档

- [Anthropic（Claude）引擎详细文档](./engines/anthropic-cn.md) — 动态 `/v1/models`、能力解析、协议矩阵、旧模型补丁与 `[ttft]` 埋点说明。
- [Google（Gemini）引擎详细文档](./engines/gemini-cn.md) — `GET /v1beta/models` 分页、非聊天与废弃/2.5 过滤、`thinkingLevel`/`thinkingBudget` 协议矩阵、`part.thought` SSE 过滤与 `[ttft]` 埋点说明。
- [翻译延迟追踪（`[ttft]`）](./performance.md) — 查看 `model` 与 `thinking` 追踪元数据。
- [WebDAV 设置同步](./webdav-settings-sync.md) — 动态 `thinkingLevel` 与单操作覆盖的跨设备同步行为。
