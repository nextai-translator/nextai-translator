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
    Button: ({ children, onClick }: { children?: React.ReactNode; onClick?: () => void }) => (
        <button type='button' onClick={onClick}>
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
})
