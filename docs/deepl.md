# DeepL

NextAI Translator can use the [DeepL API](https://developers.deepl.com/docs/api-reference/translate) for the built-in **Translate** action.

## Settings

1. Create an API key in your [DeepL API account](https://www.deepl.com/pro-api).
2. Select **DeepL** as the provider in Settings.
3. Enter the key in **DeepL API Key**.
4. Choose the endpoint that matches your account:
    - DeepL API Free: `https://api-free.deepl.com`
    - DeepL API Pro: `https://api.deepl.com`

The key is stored with the other provider settings and is included in WebDAV settings sync.

DeepL only translates text. It cannot run custom prompts or the Polishing, Summarize, Analyze, Explain Code, Big Bang, and Quick Translator actions. Select an LLM provider for those actions.

## Languages

The source language is detected by DeepL. Supported target languages are mapped to DeepL's language codes, including `EN-US`, `EN-GB`, `PT-BR`, `ZH-HANS`, and `ZH-HANT`. Arabic, Bulgarian, Czech, Danish, Dutch, English, Estonian, Finnish, French, German, Greek, Hebrew, Hungarian, Indonesian, Italian, Japanese, Korean, Polish, Portuguese, Russian, Spanish, Swedish, Thai, Turkish, Ukrainian, Vietnamese, and Chinese are covered.

Selecting an unsupported target language or a non-translation action returns an error before any API request is made.
