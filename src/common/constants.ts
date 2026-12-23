import { TranslateMode } from './translate'

export const CUSTOM_MODEL_ID = '__custom__'
export const PREFIX = '__yetone-nextai-translator'
export const miniMaxM4ThinkingLevels = ['low', 'medium', 'high', 'xhigh', 'max'] as const
export const providers = [
    'OpenAI',
    'ChatGPT',
    'Azure',
    'MiniMax',
    'Moonshot',
    'Gemini',
    'Ollama',
    'Groq',
    'Claude',
    'Kimi',
    'ChatGLM',
    'Cohere',
    'DeepSeek',
    'Cerebras',
    'TeamoRouter',
    'OpenRouter',
    'LiteLLM',
    'AtlasCloud',
] as const

export const builtinActionModes: { name: string; mode: Exclude<TranslateMode, 'big-bang'>; icon: string }[] = [
    {
        name: 'Translate',
        mode: 'translate',
        icon: 'MdOutlineGTranslate',
    },
    {
        name: 'Polishing',
        mode: 'polishing',
        icon: 'MdPalette',
    },
    {
        name: 'Summarize',
        mode: 'summarize',
        icon: 'MdOutlineSummarize',
    },
    {
        name: 'Analyze',
        mode: 'analyze',
        icon: 'MdOutlineAnalytics',
    },
    {
        name: 'Explain Code',
        mode: 'explain-code',
        icon: 'MdCode',
    },
]
export const chatgptArkoseReqParams = 'cgb=vhwi'
