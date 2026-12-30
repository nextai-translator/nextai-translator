# Xindu

1. In Settings, choose **Xindu** as the provider.
2. Get a key from [Xindu](https://xindu.xyz) and paste it into **Xindu API Key**. No environment variable is required.
3. Select a model under **API Model** and save. To use a different model for one action, choose Xindu and the model under **Per-Action Model**.

The picker requests the models available to your key from `https://xindu.xyz/v1/models`. If the list changes, use **Refresh models**. You can also enter an exact model ID in the search field. A blank key makes no model-list or translation request.

The translator uses `/v1/responses` for `gpt-6.3-astra` and `/v1/chat/completions` for other models, including `claude-opus-5-6` and `gemini-4-argon`. Model availability depends on the key. Xindu uses a separate key from OpenAI. If you enable [WebDAV sync](webdav-settings-sync.md), the encrypted settings include the Xindu key and model.
