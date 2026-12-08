export type KnownThinkingLevel = 'minimal' | 'low' | 'medium' | 'high' | 'xhigh' | 'max'
export type ThinkingLevel = string

export const THINKING_LEVEL_PATTERN = /^[a-z][a-z0-9_-]{0,31}$/

export function isThinkingLevel(value: unknown): value is ThinkingLevel {
    return typeof value === 'string' && THINKING_LEVEL_PATTERN.test(value)
}

export interface IModelThinkingSpec {
    supported: boolean
    mode: 'none' | 'level' | 'effort' | 'budget' | 'adaptive'
    canDisable: boolean
    offLevel: 'off' | 'none' | 'minimal' | 'low'
    offBudget?: number
    levels: ThinkingLevel[]
    defaultLevel: ThinkingLevel
    budgetMap?: Partial<Record<ThinkingLevel, number>>
}

export interface IModelCapabilities {
    chat: boolean
    deprecated?: boolean
    retired?: boolean
    shutdownDate?: string
    maxInputTokens?: number
    maxOutputTokens?: number
    thinking?: IModelThinkingSpec
}

export interface IListModelsOptions {
    forceRefresh?: boolean
    apiURL?: string
    noModelsAPISupport?: boolean
}

export interface IModel {
    id: string
    name: string
    description?: string
    capabilities?: IModelCapabilities
}

export interface IMessage {
    role: string
    content: string
}

export interface IMessageRequest {
    rolePrompt: string
    commandPrompt: string
    modelOverride?: string
    thinkingBudget?: number
    thinkingEnabled?: boolean
    thinkingLevel?: ThinkingLevel
    onMessage: (message: { content: string; role: string; isFullText?: boolean }) => Promise<void>
    onError: (error: string) => void
    onFinished: (reason: string) => void
    onStatusCode?: (statusCode: number) => void
    signal: AbortSignal
}

export interface IEngine {
    checkLogin: () => Promise<boolean>
    isLocal(): boolean
    supportCustomModel(): boolean
    getModel(): Promise<string>
    listModels(apiKey: string | undefined, options?: IListModelsOptions): Promise<IModel[]>
    sendMessage(req: IMessageRequest): Promise<void>
}
