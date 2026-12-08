import React from 'react'
import { createRoot } from 'react-dom/client'
import { act } from 'react-dom/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const mockListModels = vi.fn()

vi.mock('./CodeBlock', () => ({ CodeBlock: () => null }))
vi.mock('./SegmentedControl', () => ({ SegmentedControl: () => null }))

vi.mock('react-i18next', () => ({
    useTranslation: () => ({ t: (key: string) => key }),
}))

vi.mock('../engines', () => ({
    getEngine: (provider: string) => ({
        listModels: (...args: unknown[]) => mockListModels(provider, ...args),
    }),
    engineIcons: {},
    providerToEngine: {},
}))

vi.mock('baseui-sd/input', () => ({
    Input: (props: React.InputHTMLAttributes<HTMLInputElement> & { inputRef?: React.Ref<HTMLInputElement> }) => {
        const { inputRef, ...rest } = props
        return <input ref={inputRef} {...rest} />
    },
}))

vi.mock('baseui-sd/button', () => ({
    Button: ({
        children,
        onClick,
        'aria-label': ariaLabel,
    }: {
        'children'?: React.ReactNode
        'onClick'?: () => void
        'aria-label'?: string
    }) => (
        <button type='button' aria-label={ariaLabel} onClick={onClick}>
            {children}
        </button>
    ),
}))

import { APIModelSelector } from './Settings'

describe('APIModelSelector provider switch isolation', () => {
    let container: HTMLDivElement
    let root: ReturnType<typeof createRoot>

    beforeEach(() => {
        ;(globalThis as unknown as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true
        mockListModels.mockReset()
        container = document.createElement('div')
        document.body.appendChild(container)
        root = createRoot(container)
    })

    afterEach(() => {
        act(() => {
            root.unmount()
        })
        container.remove()
    })

    it('never auto-selects the previous provider model when switching providers with empty value', async () => {
        let resolveGemini!: (models: Array<{ id: string; name: string }>) => void
        const geminiPending = new Promise<Array<{ id: string; name: string }>>((resolve) => {
            resolveGemini = resolve
        })

        mockListModels.mockImplementation((provider: string) => {
            if (provider === 'Claude') {
                return Promise.resolve([{ id: 'claude-fable-5-2', name: 'Claude Fable 5.2' }])
            }
            if (provider === 'Gemini') {
                return geminiPending
            }
            return Promise.resolve([])
        })

        const onChange = vi.fn()

        // Step 1: Load Claude models on the same mounted APIModelSelector instance
        await act(async () => {
            root.render(
                <APIModelSelector
                    provider='Claude'
                    currentProvider='Claude'
                    apiKey='claude-key'
                    value='claude-fable-5-2'
                    onChange={onChange}
                />
            )
            await Promise.resolve()
        })
        expect(onChange).not.toHaveBeenCalled()

        // Step 2: Switch provider to Gemini and clear value in the same commit (PerActionModelConfig flow)
        await act(async () => {
            root.render(
                <APIModelSelector
                    provider='Gemini'
                    currentProvider='Gemini'
                    apiKey='gemini-key'
                    value=''
                    onChange={onChange}
                />
            )
            await Promise.resolve()
        })

        // Must NEVER pass the stale Claude model ID to Gemini
        expect(onChange).not.toHaveBeenCalledWith('claude-fable-5-2')
        expect(onChange).not.toHaveBeenCalled()

        // Step 3: Once Gemini models resolve, auto-select the Gemini model cleanly
        await act(async () => {
            resolveGemini([{ id: 'gemini-4-carbon', name: 'Gemini 4 Carbon' }])
            await geminiPending
            await Promise.resolve()
        })

        expect(onChange).toHaveBeenCalledTimes(1)
        expect(onChange).toHaveBeenCalledWith('gemini-4-carbon')
    })

    it('calls listModels with a single apiKey argument and reloads on manual refresh', async () => {
        mockListModels.mockResolvedValue([{ id: 'claude-opus-5-5', name: 'Claude Opus 5.5' }])

        await act(async () => {
            root.render(
                <APIModelSelector
                    provider='Claude'
                    currentProvider='Claude'
                    apiKey='sk-ant-key'
                    value='claude-opus-5-5'
                />
            )
            await Promise.resolve()
        })

        expect(mockListModels).toHaveBeenCalledTimes(1)
        expect(mockListModels).toHaveBeenLastCalledWith('Claude', 'sk-ant-key')

        // Re-rendering with unchanged props (e.g. typing an unsaved API URL) must not refetch.
        await act(async () => {
            root.render(
                <APIModelSelector
                    provider='Claude'
                    currentProvider='Claude'
                    apiKey='sk-ant-key'
                    value='claude-opus-5-5'
                />
            )
            await Promise.resolve()
        })
        expect(mockListModels).toHaveBeenCalledTimes(1)

        // Clicking Refresh models triggers a fresh listModels(apiKey) call.
        const refreshButton = container.querySelector('button[aria-label="Refresh models"]') as HTMLButtonElement | null
        expect(refreshButton).not.toBeNull()
        await act(async () => {
            refreshButton?.click()
            await Promise.resolve()
        })
        expect(mockListModels).toHaveBeenCalledTimes(2)
        expect(mockListModels).toHaveBeenLastCalledWith('Claude', 'sk-ant-key')
    })

    it('renders role="alert" with the server error message when listModels rejects', async () => {
        mockListModels.mockRejectedValueOnce(new Error('Invalid API key'))
        const onModelsLoaded = vi.fn()

        await act(async () => {
            root.render(
                <APIModelSelector
                    provider='Claude'
                    currentProvider='Claude'
                    apiKey='bad-key'
                    onModelsLoaded={onModelsLoaded}
                />
            )
            await Promise.resolve()
        })

        const alert = container.querySelector('[role="alert"]')
        expect(alert?.textContent).toBe('Invalid API key')
        expect(onModelsLoaded).toHaveBeenCalledWith([])
    })

    it('renders role="alert" when listModels rejects with a plain string (desktop fetch)', async () => {
        mockListModels.mockRejectedValueOnce('error sending request')

        await act(async () => {
            root.render(<APIModelSelector provider='Claude' currentProvider='Claude' apiKey='sk-ant-key' />)
            await Promise.resolve()
        })

        expect(container.querySelector('[role="alert"]')?.textContent).toBe('error sending request')
    })

    it('never picks a model by itself when autoSelectDefault is off', async () => {
        mockListModels.mockResolvedValue([{ id: 'claude-fable-5-2', name: 'Claude Fable 5.2' }])
        const onChange = vi.fn()

        await act(async () => {
            root.render(
                <APIModelSelector
                    provider='Claude'
                    currentProvider='Claude'
                    apiKey='sk-ant-key'
                    value=''
                    onChange={onChange}
                    autoSelectDefault={false}
                />
            )
            await Promise.resolve()
        })

        // The list is loaded, so the default would have been picked by now.
        expect(container.querySelectorAll('input[type="radio"]')).toHaveLength(1)
        expect(onChange).not.toHaveBeenCalled()
    })
})
