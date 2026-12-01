# WebDAV settings sync

1. Open **Settings → Sync** in the desktop app, the browser extension toolbar popup, or the extension options page.
2. Enter the WebDAV directory URL. For [Nutstore](https://help.jianguoyun.com/?p=5677), use `https://dav.jianguoyun.com/dav/` with your account email and [third-party app password](https://help.jianguoyun.com/?p=2064). If the server exposes a read-only root, enter a writable directory inside it.
3. Enter an encryption passphrase of at least 12 characters and select **Sync now**. In the browser, grant access to the WebDAV host when prompted.
4. Use the same directory URL and passphrase on every device. Select **Sync now** after saving changes or to pull settings changed elsewhere.

Automatic sync is off by default. Choose **3 min**, **15 min**, **30 min**, or **1 hour** to sync once and enable the schedule on this device. Choose **Off** to disable it. It runs while the desktop app (including the tray) or browser is running, even with the settings page closed. The schedule is saved in the local app or browser profile, along with the WebDAV password and encryption passphrase in plaintext. Disabling automatic sync removes the saved password and passphrase. In manual mode they are kept only in the open settings view. If an automatic sync finds a conflict, select **Sync now** to review and resolve it.

The first sync creates `nextai-translator/nextai-settings.json` under that directory. An explicit settings URL ending in `.json` from an earlier build still works. Settings changed on only one device are kept. If both copies of a setting changed since the last sync, choose which side to keep for the conflicts. Actions merge by their stable IDs, so adding different actions on different devices keeps both. Clients keep action records they cannot use in the remote file and continue syncing supported actions. Conflicts list the affected settings and actions. Sync again if either copy changes before you confirm.

The file includes portable preferences, provider API keys, custom actions, per-action model settings and the default action. Device-specific preferences such as proxy settings, shortcuts, startup, local Ollama and LiteLLM settings, and TTS stay on each device. The default provider is synchronized. If it switches to Ollama, LiteLLM, Kimi, or ChatGLM, configure that provider’s connection or sign-in separately on each device. The app encrypts the file on the device before upload. Translation history and vocabulary remain on each device.

The server must support HTTPS, `GET`, conditional `PUT`, `MKCOL` for folder creation, and version tags for conditional updates. Nutstore uses an unquoted version tag. Other servers need to return a strong HTTP `ETag`. HTTP is accepted for loopback testing. Use the final directory URL if the server normally redirects.

# WebDAV 设置同步

1. 在桌面端设置、浏览器扩展的工具栏弹窗或选项页中打开 **设置 → 同步**。
2. 填写 WebDAV 目录地址。使用[坚果云](https://help.jianguoyun.com/?p=5677)时，填写 `https://dav.jianguoyun.com/dav/`、账号邮箱和[第三方应用密码](https://help.jianguoyun.com/?p=2064)。如果服务器的根目录只读，请填写其下可写的目录地址。
3. 输入至少 12 个字符的加密口令并点击 **立即同步**。浏览器弹出权限提示时，允许访问 WebDAV 服务器。
4. 在每台设备上使用相同的目录 URL 和口令。保存设置后或需要获取其他设备的修改时，点击 **立即同步**。

自动同步默认关闭。直接选择 **3 分钟**、**15 分钟**、**30 分钟** 或 **1 小时**，即可立即同步一次并启用本机的定时任务。选择 **关闭** 可停用定时同步。桌面应用在后台托盘运行时或浏览器运行时，即使关闭设置页也会同步。同步间隔保存在本机应用或浏览器配置中，WebDAV 密码和加密口令也以明文保存在该配置中。关闭自动同步会移除已保存的密码和口令。手动模式下，密码和口令只在当前打开的设置页中保留。如果自动同步发现冲突，请点击 **立即同步** 查看并处理。

首次同步会在该目录下创建 `nextai-translator/nextai-settings.json`。此前使用的以 `.json` 结尾的完整文件地址也可以继续使用。只在一台设备上改动的设置会自动合并。同一设置在上次同步后两端都有修改时，可以选择保留哪一端的值。自定义操作按稳定 ID 合并，因此不同设备各自新增的操作都会保留。客户端会保留远端无法使用的操作记录，并继续同步支持的操作。界面会列出有冲突的设置和操作。确认前如果任一端发生变化，请重新同步。

同步范围包括可跨设备使用的偏好、服务商 API 密钥、自定义操作、操作模型设置和默认操作。代理、快捷键、开机启动、本地 Ollama 和 LiteLLM 设置、语音设置等设备相关的偏好保留在各设备上。默认服务商会同步。若切换到 Ollama、LiteLLM、Kimi 或 ChatGLM，请在每台设备上分别配置连接或登录。文件在设备上加密后再上传。翻译历史和生词本保留在各设备上。

服务器需支持 HTTPS、`GET`、带条件的 `PUT`、用于建目录的 `MKCOL`，以及用于条件更新的版本标记。坚果云使用不带引号的版本标记，其他服务器需返回标准的强 `ETag`。本机回环地址可以使用 HTTP 测试。如果服务器会重定向，请直接填写最终的目录 URL。
