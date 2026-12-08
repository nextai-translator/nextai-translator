import React, { useCallback, useEffect, useLayoutEffect, useMemo, useReducer, useRef, useState } from 'react'
import { useTranslation, Trans } from 'react-i18next'
import toast from 'react-hot-toast/headless'
import { Client as Styletron } from 'styletron-engine-atomic'
import { Provider as StyletronProvider } from 'styletron-react'
import { BaseProvider } from 'baseui-sd'
import { Textarea } from 'baseui-sd/textarea'
import { createUseStyles } from 'react-jss'
import { AiOutlineFileSync } from 'react-icons/ai'
import { IoSettingsOutline, IoChevronBackOutline, IoChevronForwardOutline } from 'react-icons/io5'
import { TiArrowBack } from 'react-icons/ti'
import { TbArrowsExchange, TbCsv } from 'react-icons/tb'
import { MdOutlineGrade, MdGrade, MdHistory, MdBrowserUpdated } from 'react-icons/md'
import * as mdIcons from 'react-icons/md'
import { StatefulTooltip } from 'baseui-sd/tooltip'
import {
    detectLang,
    getLangConfig,
    pickTranslateAutoTargetLang,
    sourceLanguages,
    targetLanguages,
    LangCode,
} from '../lang'
import { translate, TranslateMode } from '../translate'
import { Select, Value, Option } from 'baseui-sd/select'
import { RxCross2, RxEnter, RxReload, RxStop } from 'react-icons/rx'
import { LuStar, LuStarOff } from 'react-icons/lu'
import { clsx } from 'clsx'
import { Button } from 'baseui-sd/button'
import { ErrorBoundary } from 'react-error-boundary'
import { ErrorFallback } from '../components/ErrorFallback'
import {
    defaultAPIURL,
    defaultGeminiAPIURL,
    exportToCsv,
    isDesktopApp,
    isTauri,
    getAssetUrl,
    isUserscript,
    setSettings,
    isBrowserExtensionContentScript,
    isMacOS,
} from '../utils'
import { beginPerfTrace, finishPerfTrace, markPerfOnce } from '../perf'
import { CUSTOM_MODEL_ID } from '../constants'
import { getCachedModelCapabilitiesSync } from '../engines/model-cache'
import {
    buildTranslationThinkingCacheKey,
    normalizeModelId,
    resolveActionThinking,
    resolveModelThinkingSpec,
} from '../engines/model-capabilities'
import { InnerSettings } from './Settings'
import { containerID, popupCardInnerContainerId, zIndex } from '../../browser-extension/content_script/consts'
import Dropzone from 'react-dropzone'
import { RecognizeResult, createWorker } from 'tesseract.js'
import { BsTextareaT } from 'react-icons/bs'
import { FcIdea } from 'react-icons/fc'
import rocket from '../assets/images/rocket.gif'
import partyPopper from '../assets/images/party-popper.gif'
import { listen, type Event, type UnlistenFn } from '@tauri-apps/api/event'
import IpLocationNotification from '../components/IpLocationNotification'
import { HighlightInTextarea } from '../highlight-in-textarea'
import { LRUCache } from 'lru-cache'
import { ISettings, IThemedStyleProps } from '../types'
import { useTheme } from '../hooks/useTheme'
import { Tooltip } from './Tooltip'
import { useSettings } from '../hooks/useSettings'
import Vocabulary from './Vocabulary'
import { useCollectedWordTotal } from '../hooks/useCollectedWordTotal'
import { Modal, ModalBody, ModalHeader } from 'baseui-sd/modal'
import { vocabularyService } from '../services/vocabulary'
import { Action, VocabularyItem, HistoryItem } from '../internal-services/db'
import { CopyButton } from './CopyButton'
import { useLiveQuery } from 'dexie-react-hooks'
import { actionService } from '../services/action'
import { historyService } from '../services/history'
import { ActionManager } from './ActionManager'
import { TranslationHistory } from './TranslationHistory'
import { GrMoreVertical } from 'react-icons/gr'
import { StatefulPopover } from 'baseui-sd/popover'
import { StatefulMenu } from 'baseui-sd/menu'
import { IconType } from 'react-icons'
import { GiPlatform } from 'react-icons/gi'
import { IoIosRocket } from 'react-icons/io'
import 'katex/dist/katex.min.css'
import Latex from 'react-latex-next'
import { Markdown } from './Markdown'
import useResizeObserver from 'use-resize-observer'
import _ from 'underscore'
import { GlobalSuspense } from './GlobalSuspense'
import { useLazyEffect } from '../usehooks'
import LogoWithText, { type LogoWithTextRef } from './LogoWithText'
import Toaster from './Toaster'
import { PhoneticText } from './PhoneticText'
import { segmentSpeechText } from '../tts/speech-segments'
import { readFile } from '@tauri-apps/plugin-fs'
import { WebviewWindow } from '@tauri-apps/api/webviewWindow'
import { useDeepCompareCallback } from 'use-deep-compare'
import { useTranslatorStore, setStoreTranslatedText, setStoreIsTranslating } from '../store'
import useSWR from 'swr'
import {
    IPromotionResponse,
    checkShouldShowPromotionNotification,
    fetchPromotions,
    choicePromotionItem,
    IPromotionItem,
} from '../services/promotion'
import { usePromotionShowed } from '../hooks/usePromotionShowed'
import { SpeakerIcon } from './SpeakerIcon'
import { HoverableText, WordHoverProvider } from './WordHoverCard'
import { Provider, engineIcons, getEngine, providerToEngine } from '../engines'
import color from 'color'
import { useAtom } from 'jotai'
import { showSettingsAtom } from '../store/setting'

const cache = new LRUCache({
    max: 500,
    maxSize: 5000,
    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    sizeCalculation: (_value, _key) => {
        return 1
    },
})

function genLangOptions(langs: [LangCode, string][]): Value {
    return langs.reduce((acc, [id, label]) => {
        return [
            ...acc,
            {
                id,
                label,
            } as Option,
        ]
    }, [] as Value)
}
const EDITOR_HEIGHT_KEY = 'translator_editor_height'

const sourceLangOptions = genLangOptions(sourceLanguages)
const targetLangOptions = genLangOptions(targetLanguages)

// The speaker icon handles its own clicks; pass on a click that lands on the
// padding around it, so the whole button speaks and not only the icon.
const clickSpeakerIcon = (event: React.MouseEvent<HTMLDivElement>) => {
    if (event.target === event.currentTarget) {
        ;(event.currentTarget.firstElementChild as HTMLElement | null)?.click()
    }
}

const isProviderValue = (value: unknown): value is Provider => {
    return typeof value === 'string' && Object.prototype.hasOwnProperty.call(providerToEngine, value)
}

const useStyles = createUseStyles({
    'popupCard': {
        height: '100%',
        boxSizing: 'border-box',
    },
    'footer': (props: IThemedStyleProps) => ({
        boxSizing: 'border-box',
        color: props.theme.colors.contentSecondary,
        position: 'fixed',
        width: '100%',
        height: '42px',
        left: '0',
        bottom: '0',
        paddingLeft: '14px',
        paddingRight: '14px',
        display: 'flex',
        alignItems: 'center',
        gap: '10px',
        backdropFilter: 'blur(20px)',
        WebkitBackdropFilter: 'blur(20px)',
        borderTop: `1px solid ${props.themeType === 'dark' ? 'rgba(255,255,255,0.06)' : 'rgba(0,0,0,0.06)'}`,
        transition: 'background 0.3s ease',
    }),
    'footerActions': {
        marginInlineStart: 'auto',
        display: 'flex',
        flexDirection: 'row',
        alignItems: 'center',
        gap: '8px',
    },
    'updateButton': (props: IThemedStyleProps) => ({
        'height': '24px',
        'padding': '0 11px',
        'border': 'none',
        'borderRadius': '999px',
        'background': props.themeType === 'dark' ? 'rgba(76, 132, 255, 0.16)' : 'rgba(39, 110, 241, 0.09)',
        'color': props.themeType === 'dark' ? props.theme.colors.accent200 : props.theme.colors.accent,
        'cursor': 'pointer',
        'display': 'flex',
        'alignItems': 'center',
        'gap': '5px',
        'fontFamily': 'inherit',
        'fontSize': '11px',
        'fontWeight': 500,
        'lineHeight': 1,
        'whiteSpace': 'nowrap',
        'transition': 'background 160ms ease',
        '&:hover': {
            background: props.themeType === 'dark' ? 'rgba(76, 132, 255, 0.24)' : 'rgba(39, 110, 241, 0.14)',
        },
        '&:active': {
            background: props.themeType === 'dark' ? 'rgba(76, 132, 255, 0.3)' : 'rgba(39, 110, 241, 0.18)',
        },
        '&:focus-visible': {
            outline: `2px solid ${props.theme.colors.accent}`,
            outlineOffset: '2px',
        },
    }),
    'updateVersion': {
        opacity: 0.65,
        fontWeight: 400,
        fontVariantNumeric: 'tabular-nums',
    },
    'poweredBy': (props: IThemedStyleProps) => ({
        fontSize: '12px',
        color: props.theme.colors.contentTertiary,
        display: 'flex',
        flexDirection: 'row',
        alignItems: 'center',
        gap: '4px',
    }),
    'brand': {
        display: 'flex',
        flexDirection: 'row',
        alignItems: 'center',
        gap: '3px',
    },
    'popupCardHeaderContainer': (props: IThemedStyleProps) =>
        props.isDesktopApp
            ? {
                  'position': 'fixed',
                  'backdropFilter': 'blur(20px)',
                  'WebkitBackdropFilter': 'blur(20px)',
                  'zIndex': 1,
                  'left': 0,
                  'top': 0,
                  'width': '100%',
                  'boxSizing': 'border-box',
                  'padding': isMacOS ? '30px 16px 10px' : '10px 16px',
                  'background': props.themeType === 'dark' ? 'rgba(31, 31, 31, 0.65)' : 'rgba(255, 255, 255, 0.65)',
                  'display': 'flex',
                  'flexDirection': 'row',
                  'flexFlow': 'row nowrap',
                  'cursor': 'move',
                  'alignItems': 'center',
                  'borderBottom': `1px solid ${
                      props.themeType === 'dark' ? 'rgba(255,255,255,0.06)' : 'rgba(0,0,0,0.06)'
                  }`,
                  'transition': 'background 0.3s ease',
                  '-ms-user-select': 'none',
                  '-webkit-user-select': 'none',
                  'user-select': 'none',
              }
            : {
                  'display': 'flex',
                  'flexDirection': 'row',
                  'cursor': 'move',
                  'alignItems': 'center',
                  'padding': '10px 16px',
                  'borderBottom': `1px solid ${
                      props.themeType === 'dark' ? 'rgba(255,255,255,0.06)' : 'rgba(0,0,0,0.06)'
                  }`,
                  'minWidth': '612px',
                  '-ms-user-select': 'none',
                  '-webkit-user-select': 'none',
                  'user-select': 'none',
              },
    'paragraph': {
        'margin': '0.5em 0',
        '-ms-user-select': 'text',
        '-webkit-user-select': 'text',
        'user-select': 'text',
    },
    'popupCardHeaderButtonGroup': (props: IThemedStyleProps) => ({
        'display': 'flex',
        'flexDirection': 'row',
        'alignItems': 'center',
        'gap': '4px',
        'marginInlineStart': '10px',
        '@media screen and (max-width: 460px)': {
            marginInlineStart: props.isDesktopApp ? '5px' : undefined,
        },
    }),
    'popupCardHeaderMoreActionsContainer': () => ({
        display: 'flex',
        flexDirection: 'row',
        alignItems: 'center',
        marginInlineStart: 5,
    }),
    'popupCardHeaderMoreActionsBtn': (props: IThemedStyleProps) => ({
        'cursor': 'pointer',
        'display': 'flex',
        'alignItems': 'center',
        'justifyContent': 'center',
        'padding': '5px',
        'borderRadius': '8px',
        'transition': 'all 0.2s cubic-bezier(0.4, 0, 0.2, 1)',
        '& *': {
            fill: props.theme.colors.contentPrimary,
            color: props.theme.colors.contentPrimary,
            stroke: props.theme.colors.contentPrimary,
            transition: 'all 0.2s ease',
        },
        '&:hover': {
            background: props.themeType === 'dark' ? 'rgba(255,255,255,0.08)' : 'rgba(0,0,0,0.05)',
            transform: 'scale(1.05)',
        },
        '&:active': {
            transform: 'scale(0.95)',
        },
    }),
    'popupCardHeaderActionsContainer': (props: IThemedStyleProps) => ({
        'box-sizing': 'border-box',
        'display': 'flex',
        'flexShrink': 0,
        'flexDirection': 'row',
        'alignItems': 'center',
        'padding': props.showLogo ? '5px 10px' : '5px 10px 5px 0px',
        'gap': '10px',
        '@media screen and (max-width: 460px)': {
            padding: props.isDesktopApp ? '5px 0' : undefined,
            gap: props.isDesktopApp ? '5px' : undefined,
        },
    }),
    'from': (props: IThemedStyleProps) => ({
        display: 'flex',
        color: props.theme.colors.contentTertiary,
        fontSize: '12px',
        flexShrink: 0,
    }),
    'arrow': (props: IThemedStyleProps) => ({
        'display': 'flex',
        'color': props.theme.colors.contentTertiary,
        'cursor': 'pointer',
        'borderRadius': '8px',
        'padding': '5px',
        'transition': 'all 0.2s cubic-bezier(0.4, 0, 0.2, 1)',
        '&:hover': {
            color: props.theme.colors.contentPrimary,
            background: props.themeType === 'dark' ? 'rgba(255,255,255,0.08)' : 'rgba(0,0,0,0.05)',
            transform: 'scale(1.1)',
        },
        '&:active': {
            transform: 'scale(0.9)',
        },
    }),
    'to': (props: IThemedStyleProps) => ({
        display: 'flex',
        color: props.theme.colors.contentTertiary,
        fontSize: '12px',
        flexShrink: 0,
    }),
    'popupCardContentContainer': (props: IThemedStyleProps) => ({
        paddingTop: props.isDesktopApp ? '52px' : undefined,
        display: 'flex',
        flexDirection: 'column',
    }),
    'loadingContainer': {
        margin: '0 auto',
        display: 'flex',
        flexDirection: 'row',
        alignItems: 'center',
        gap: '10px',
    },
    'popupCardEditorContainer': {
        display: 'flex',
        flexDirection: 'column',
        padding: '18px 18px 14px',
    },
    'popupCardTranslatedContainer': (props: IThemedStyleProps) => ({
        'position': 'relative',
        'padding': '30px 18px 18px 18px',
        'border-top': `1px solid ${props.themeType === 'dark' ? 'rgba(255,255,255,0.06)' : 'rgba(0,0,0,0.06)'}`,
        '-ms-user-select': 'none',
        '-webkit-user-select': 'none',
        'user-select': 'none',
    }),
    'tokenCount': (props: IThemedStyleProps) => ({
        color: props.theme.colors.contentTertiary,
        fontSize: '12px',
        fontFamily: 'monospace',
        opacity: 0.7,
    }),
    'actionStr': (props: IThemedStyleProps) => ({
        position: 'absolute',
        display: 'flex',
        flexDirection: 'row',
        alignItems: 'center',
        gap: '6px',
        top: '0',
        left: '50%',
        transform: 'translateX(-50%) translateY(-50%)',
        fontSize: '10px',
        padding: '4px 16px',
        borderRadius: '12px',
        background: props.theme.colors.backgroundTertiary,
        color: props.theme.colors.contentSecondary,
        fontWeight: 500,
        letterSpacing: '0.03em',
    }),
    'error': (props: IThemedStyleProps) => ({
        background: props.themeType === 'dark' ? 'rgba(220, 38, 38, 0.15)' : '#fef2f2',
        color: props.themeType === 'dark' ? '#fca5a5' : '#dc2626',
    }),
    'caret': {
        marginInlineStart: '4px',
        borderInlineEnd: '0.2em solid #888',
        animation: '$caret 600ms ease-in-out infinite',
    },
    '@keyframes caret': {
        '0%, 100%': {
            borderColor: '#888',
        },
        '50%': {
            borderColor: 'transparent',
        },
    },
    'popupCardTranslatedContentContainer': (props: IThemedStyleProps) => ({
        'marginTop': '-14px',
        'display': 'flex',
        'overflowY': 'auto',
        'color': props.themeType === 'dark' ? props.theme.colors.contentSecondary : props.theme.colors.contentPrimary,
        '& *': {
            '-ms-user-select': 'text',
            '-webkit-user-select': 'text',
            'user-select': 'text',
        },
        '& > div': {
            width: '100%',
        },
    }),
    'errorMessage': (props: IThemedStyleProps) => ({
        'display': 'flex',
        'color': props.themeType === 'dark' ? '#fca5a5' : '#dc2626',
        'alignItems': 'center',
        'gap': '8px',
        'fontSize': '13px',
        'padding': '10px 14px',
        'borderRadius': '10px',
        'background': props.themeType === 'dark' ? 'rgba(220, 38, 38, 0.1)' : 'rgba(220, 38, 38, 0.05)',
        'border': `1px solid ${props.themeType === 'dark' ? 'rgba(220, 38, 38, 0.15)' : 'rgba(220, 38, 38, 0.08)'}`,
        '& *': {
            '-ms-user-select': 'text',
            '-webkit-user-select': 'text',
            'user-select': 'text',
        },
    }),
    'actionButtonsContainer': {
        display: 'flex',
        flexDirection: 'row',
        alignItems: 'center',
        gap: '4px',
        marginTop: '4px',
    },
    'actionButton': (props: IThemedStyleProps) => ({
        'color': props.theme.colors.contentSecondary,
        'cursor': 'pointer',
        'display': 'flex',
        'alignItems': 'center',
        'justifyContent': 'center',
        'padding': '7px',
        'borderRadius': '8px',
        'transition': 'all 0.2s cubic-bezier(0.4, 0, 0.2, 1)',
        '&:hover': {
            color: props.theme.colors.contentPrimary,
            background: props.themeType === 'dark' ? 'rgba(255,255,255,0.08)' : 'rgba(0,0,0,0.05)',
            transform: 'scale(1.08)',
        },
        '&:active': {
            transform: 'scale(0.92)',
        },
    }),
    'clearInputButton': (props: IThemedStyleProps) => ({
        'position': 'absolute',
        'top': '4px',
        'right': '4px',
        'zIndex': 1,
        'display': 'flex',
        'alignItems': 'center',
        'justifyContent': 'center',
        'width': '28px',
        'height': '28px',
        'padding': 0,
        'border': 'none',
        'borderRadius': '6px',
        'background': 'transparent',
        'color': props.theme.colors.contentTertiary,
        'cursor': 'pointer',
        'transition': 'color 0.15s ease, background 0.15s ease',
        '&:hover': {
            color: props.theme.colors.contentPrimary,
            background: props.themeType === 'dark' ? 'rgba(255,255,255,0.08)' : 'rgba(0,0,0,0.05)',
        },
        '&:active': {
            transform: 'scale(0.97)',
        },
    }),
    'actionButtonDisabled': (props: IThemedStyleProps) => ({
        color: props.theme.colors.buttonDisabledText,
        cursor: 'default',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        padding: '7px',
        borderRadius: '8px',
        opacity: 0.4,
    }),
    'enterHint': (props: IThemedStyleProps) => ({
        color: props.theme.colors.contentTertiary,
        fontSize: '11px',
        opacity: 0.7,
    }),
    'writing': {
        'marginInlineStart': '3px',
        'width': '10px',
        '&::after': {
            content: '"✍️"',
            animation: '$writing 1.3s infinite',
        },
    },
    '@keyframes writing': {
        '50%': {
            marginInlineStart: '-3px',
            marginBottom: '-3px',
        },
    },
    'dropZone': (props: IThemedStyleProps) => ({
        'display': 'flex',
        'flexDirection': 'column',
        'alignItems': 'center',
        'justifyContent': 'center',
        'padding-left': '3px',
        'padding-right': '3px',
        'borderRadius': '12px',
        'cursor': 'pointer',
        'transition': 'all 0.25s cubic-bezier(0.4, 0, 0.2, 1)',
        '-ms-user-select': 'none',
        '-webkit-user-select': 'none',
        'user-select': 'none',
        'border': `1.5px dashed ${props.themeType === 'dark' ? 'rgba(255,255,255,0.12)' : 'rgba(0,0,0,0.1)'}`,
        'background': props.themeType === 'dark' ? 'rgba(255,255,255,0.03)' : 'rgba(0,0,0,0.02)',
        'color': props.theme.colors.contentSecondary,
        '&:hover': {
            background: props.themeType === 'dark' ? 'rgba(255,255,255,0.06)' : 'rgba(0,0,0,0.04)',
            borderColor: props.themeType === 'dark' ? 'rgba(255,255,255,0.2)' : 'rgba(0,0,0,0.15)',
        },
    }),
    'fileDragArea': (props: IThemedStyleProps) => ({
        padding: '16px',
        display: 'flex',
        justifyContent: 'center',
        marginBottom: '10px',
        fontSize: '12px',
        borderRadius: '12px',
        border: `2px dashed ${props.themeType === 'dark' ? 'rgba(255,255,255,0.12)' : 'rgba(0,0,0,0.1)'}`,
        background: props.themeType === 'dark' ? 'rgba(255,255,255,0.03)' : 'rgba(0,0,0,0.02)',
        color: props.theme.colors.contentSecondary,
        transition: 'all 0.25s cubic-bezier(0.4, 0, 0.2, 1)',
    }),
    'OCRStatusBar': (props: IThemedStyleProps) => ({
        color: props.theme.colors.contentSecondary,
    }),
    'vocabulary': {
        position: 'fixed',
        width: '100%',
        height: '100%',
        top: 0,
        left: 0,
        display: 'flex',
        justifyContent: 'center',
        alignItems: 'center',
        background: 'rgba(0,0,0,0.35)',
        backdropFilter: 'blur(12px)',
        WebkitBackdropFilter: 'blur(12px)',
    },
    'flexPlaceHolder': {
        marginInlineEnd: 'auto',
    },
    'popupCardContentContainerBackgroundBlur': {
        'height': '100vh',
        'boxSizing': 'border-box',
        'overflow': 'auto',
        'paddingTop': isMacOS ? '82px' : '58px',
        'paddingBottom': '42px',
        'scrollbarWidth': 'none',
        '&::-webkit-scrollbar': {
            display: 'none',
        },
        'mask': 'linear-gradient(180deg, #0000 58px, #000f 72px, #000f calc(100% - 60px), #0000 calc(100% - 40px));',
    },
    // Desktop: the window holds still and only the translation scrolls, inside its own panel, so a
    // scrollbar coming and going never shifts the toolbar and the input sideways (#1992).
    'desktopContentContainer': {
        height: '100vh',
        boxSizing: 'border-box',
        paddingBottom: '42px',
        overflowY: 'auto',
    },
    'desktopTranslatedPanel': (props: IThemedStyleProps) => ({
        flex: '1 1 auto',
        minHeight: '96px',
        display: 'flex',
        flexDirection: 'column',
        margin: '0 18px 12px',
        // The window's own colour, outlined by a hairline: a tinted fill
        // read as a patch over the background. The padding is a pixel less
        // on each side, for the border, so the translation stays in place.
        padding: '21px 5px 5px 13px',
        border: `1px solid ${props.themeType === 'dark' ? 'rgba(255,255,255,0.1)' : 'rgba(0,0,0,0.08)'}`,
        borderRadius: '10px',
        background: 'transparent',
    }),
    'desktopTranslatedBody': {
        flex: '1 1 auto',
        minHeight: 0,
        display: 'flex',
        flexDirection: 'column',
    },
    'desktopTranslatedScroll': {
        flex: '1 1 auto',
        minHeight: 0,
        paddingInlineEnd: '8px',
        scrollbarGutter: 'stable',
    },
    'desktopActionButtons': {
        flexShrink: 0,
        paddingInlineEnd: '2px',
    },
})

interface IActionStrItem {
    beforeStr: string
    afterStr: string
}

const actionStrItems: Record<TranslateMode, IActionStrItem> = {
    'analyze': {
        beforeStr: 'Analyzing...',
        afterStr: 'Analyzed',
    },
    'polishing': {
        beforeStr: 'Polishing...',
        afterStr: 'Polished',
    },
    'translate': {
        beforeStr: 'Translating...',
        afterStr: 'Translated',
    },
    'summarize': {
        beforeStr: 'Summarizing...',
        afterStr: 'Summarized',
    },
    'explain-code': {
        beforeStr: 'Explaining...',
        afterStr: 'Explained',
    },
    'big-bang': {
        beforeStr: 'Writing...',
        afterStr: 'Written',
    },
}

export interface TesseractResult extends RecognizeResult {
    text: string
}

export interface MovementXY {
    x: number
    y: number
}

export interface IInnerTranslatorProps {
    uuid?: string
    writing?: boolean
    autoFocus?: boolean
    showSettingsIcon?: boolean
    showSettings?: boolean
    defaultShowSettings?: boolean
    containerStyle?: React.CSSProperties
    editorRows?: number
    showLogo?: boolean
    showSync?: boolean
    onSettingsSave?: (oldSettings: ISettings) => void
    onSettingsShow?: (isShow: boolean) => void
}

export interface ITranslatorProps extends IInnerTranslatorProps {
    engine: Styletron
}

// One entry in the in-session back/forward navigation stack: everything
// needed to restore a translation view without re-running the translation.
interface INavigationEntry {
    text: string
    translatedText: string
    isWordMode: boolean
    sourceLang: LangCode
    targetLang: LangCode
    actionId?: number
    actionMode?: string
    provider?: Provider
    engineModel?: string
}

const DEFAULT_CLAUDE_API_URL = 'https://api.anthropic.com'

function shouldShowThinkingBadge(action: Action | undefined, settings: ISettings): boolean {
    const effectiveProvider = action?.provider || settings.provider
    if (effectiveProvider === 'Claude') {
        const effectiveModel =
            action?.apiModel ||
            (settings.claudeAPIModel === CUSTOM_MODEL_ID
                ? settings.claudeCustomModelName ?? ''
                : settings.claudeAPIModel ?? '')
        const claudeApiUrl = settings.claudeAPIURL?.trim() || DEFAULT_CLAUDE_API_URL
        const cachedCaps = effectiveModel
            ? getCachedModelCapabilitiesSync('Claude', claudeApiUrl, settings.claudeAPIKey, effectiveModel)
            : undefined
        const spec = resolveModelThinkingSpec('Claude', effectiveModel, cachedCaps)
        if (!spec.supported) {
            return false
        }
        const actionThinking = resolveActionThinking(action, 'Claude')
        return Boolean(actionThinking.thinkingEnabled ?? settings.claudeThinking)
    }
    if (effectiveProvider === 'Gemini') {
        const effectiveModel = normalizeModelId(action?.apiModel || settings.geminiAPIModel || '')
        const geminiApiUrl = settings.geminiAPIURL?.trim() || defaultGeminiAPIURL
        const cachedCaps = effectiveModel
            ? getCachedModelCapabilitiesSync('Gemini', geminiApiUrl, settings.geminiAPIKey, effectiveModel)
            : undefined
        const spec = resolveModelThinkingSpec('Gemini', effectiveModel, cachedCaps)
        if (!spec.supported) {
            return false
        }
        const actionThinking = resolveActionThinking(action, 'Gemini')
        return Boolean(actionThinking.thinkingEnabled ?? settings.thinkingEnabled)
    }
    return false
}

export function Translator(props: ITranslatorProps) {
    const { theme } = useTheme()

    return (
        <ErrorBoundary FallbackComponent={ErrorFallback}>
            <div>
                <StyletronProvider value={props.engine}>
                    <BaseProvider theme={theme} zIndex={isBrowserExtensionContentScript() ? Number(zIndex) : undefined}>
                        <GlobalSuspense>
                            <InnerTranslator {...props} />
                        </GlobalSuspense>
                    </BaseProvider>
                </StyletronProvider>
            </div>
        </ErrorBoundary>
    )
}

function InnerTranslator(props: IInnerTranslatorProps) {
    const [showSettings, setShowSettings] = useAtom(showSettingsAtom)

    useEffect(() => {
        setShowSettings(props.showSettings ?? false)
    }, [props.showSettings, props.uuid, setShowSettings])

    const { onSettingsShow } = props

    useEffect(() => {
        onSettingsShow?.(showSettings)
    }, [onSettingsShow, showSettings])

    const { showLogo = true } = props

    const [refreshActionsFlag, refreshActions] = useReducer((x: number) => x + 1, 0)

    useEffect(() => {
        if (!isDesktopApp()) {
            return
        }
        let unlisten: UnlistenFn | undefined
        listen('refresh-actions', () => {
            refreshActions()
        }).then((cb: UnlistenFn) => {
            unlisten = cb
        })
        return () => {
            unlisten?.()
        }
    }, [])

    const [showActionManager, setShowActionManager] = useState(false)
    const [isHistoryOpen, setIsHistoryOpen] = useState(false)
    const [availableUpdate, setAvailableUpdate] = useState<{ version: string } | null>(null)

    useEffect(() => {
        if (!isTauri()) {
            return undefined
        }

        let disposed = false
        let unlistenUpdateStatus: UnlistenFn | undefined

        listen<{ version: string } | null>('update-status-changed', ({ payload }) => {
            if (!disposed) {
                setAvailableUpdate(payload)
            }
        }).then((unlisten) => {
            if (disposed) {
                unlisten()
                return
            }
            unlistenUpdateStatus = unlisten
        })

        import('@/tauri/bindings')
            .then(({ commands }) => commands.getUpdateResult())
            .then(([hasChecked, result]) => {
                if (!disposed && hasChecked) {
                    setAvailableUpdate(result)
                }
            })
            .catch((error) => console.error('Failed to read update status', error))

        return () => {
            disposed = true
            unlistenUpdateStatus?.()
        }
    }, [])

    const [translationFlag, forceTranslate] = useReducer((x: number) => x + 1, 0)
    const translationIDRef = useRef(0)
    const skipNextTranslateRef = useRef(false)
    const historyEntryIdRef = useRef<number | null>(null)
    const lastHistoryKeyRef = useRef<string | null>(null)

    const editorRef = useRef<HTMLTextAreaElement>(null)
    const isCompositing = useRef(false)
    const [selectedWord, setSelectedWord] = useState('')
    const [vocabularyType, setVocabularyType] = useState<'hide' | 'vocabulary' | 'article'>('hide')
    const highlightRef = useRef<HighlightInTextarea | null>(null)
    const [showWordbookButtons, setShowWordbookButtons] = useState(false)
    const { t, i18n } = useTranslation()
    const { settings } = useSettings()
    const settingsRef = useRef(settings)
    useEffect(() => {
        settingsRef.current = settings
    }, [settings])

    useEffect(() => {
        // eslint-disable-next-line @typescript-eslint/no-explicit-any
        if (settings?.i18n !== (i18n as any).language) {
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            ;(i18n as any).changeLanguage(settings?.i18n)
        }
    }, [i18n, settings.i18n])

    useEffect(() => {
        if (!settings) {
            return
        }
        const engine = getEngine(settings.provider)
        engine.getModel().then((model) => {
            setTranslateDeps((prev) => {
                return {
                    ...prev,
                    provider: settings.provider,
                    engineModel: model,
                }
            })
        })
    }, [settings])

    const [autoFocus, setAutoFocus] = useState(false)

    useEffect(() => {
        if (highlightRef.current) {
            if (props.autoFocus) {
                setAutoFocus(false)
                setTimeout(() => {
                    setAutoFocus(true)
                }, 500)
            }
            return
        }
        const editor = editorRef.current
        if (!editor) {
            return undefined
        }
        highlightRef.current = new HighlightInTextarea(editor, { highlight: [] })
        if (props.autoFocus) {
            editor.focus()
        }
    }, [props.autoFocus])

    useEffect(() => {
        const editor = editorRef.current
        if (!editor) {
            return undefined
        }
        editor.focus()
        editor.spellcheck = false
    }, [props.uuid, showSettings])

    // Keep the height the input box was dragged to with its resize grip across restarts (#1986).
    useEffect(() => {
        const editor = editorRef.current
        if (!editor || !isDesktopApp()) {
            return undefined
        }
        const saved = Number(localStorage.getItem(EDITOR_HEIGHT_KEY))
        if (saved > 0) {
            editor.style.height = `${Math.min(saved, Math.round(window.innerHeight * 0.7))}px`
        }
        let heightAtPress = 0
        const onPointerDown = () => {
            heightAtPress = editor.offsetHeight
        }
        const onPointerUp = () => {
            if (heightAtPress && editor.style.height && editor.offsetHeight !== heightAtPress) {
                localStorage.setItem(EDITOR_HEIGHT_KEY, String(editor.offsetHeight))
            }
            heightAtPress = 0
        }
        editor.addEventListener('pointerdown', onPointerDown)
        window.addEventListener('pointerup', onPointerUp)
        return () => {
            editor.removeEventListener('pointerdown', onPointerDown)
            window.removeEventListener('pointerup', onPointerUp)
        }
    }, [])

    useEffect(() => {
        if (!isTauri()) {
            return undefined
        }
        let unlisten: UnlistenFn | undefined
        const appWindow = WebviewWindow.getCurrent()
        appWindow
            .listen('tauri://focus', () => {
                const editor = editorRef.current
                if (!editor) {
                    return
                }
                editor.focus()
            })
            .then((cb: UnlistenFn) => {
                unlisten = cb
            })
        return () => {
            unlisten?.()
        }
    }, [])

    const [highlightWords, setHighlightWords] = useState<string[]>([])
    const [speakingInputRange, setSpeakingInputRange] = useState<[number, number]>()

    useEffect(() => {
        if (!highlightRef.current?.highlight) {
            return
        }
        if (speakingInputRange) {
            highlightRef.current.highlight.highlight = {
                highlight: speakingInputRange,
                className: 'yetone-hit-speaking',
            }
        } else if (selectedWord) {
            highlightRef.current.highlight.highlight = [selectedWord]
        } else {
            highlightRef.current.highlight.highlight = [...highlightWords]
        }
        highlightRef.current.handleInput()
    }, [selectedWord, highlightWords, speakingInputRange])

    const [activateAction, setActivateAction] = useState<Action>()

    const currentTranslateMode = useMemo(() => {
        editorRef.current?.focus()
        if (!activateAction) {
            return undefined
        }
        return activateAction.mode
    }, [activateAction])

    useLiveQuery(async () => {
        if (settings?.defaultTranslateMode && settings.defaultTranslateMode !== 'nop') {
            let action: Action | undefined
            const actionID = parseInt(settings.defaultTranslateMode, 10)
            if (isNaN(actionID)) {
                action = await actionService.getByMode(settings.defaultTranslateMode)
            } else {
                action = await actionService.get(actionID)
            }
            setActivateAction(action)
        }
    }, [settings.defaultTranslateMode])

    const headerRef = useRef<HTMLDivElement>(null)
    const { width: headerWidth = 0 } = useResizeObserver<HTMLDivElement>({ ref: headerRef })
    // The desktop header is fixed over the content, so the content starts below its full height.
    const { height: headerOuterHeight = 0 } = useResizeObserver<HTMLDivElement>({
        ref: headerRef,
        box: 'border-box',
    })

    const logoWithTextRef = useRef<LogoWithTextRef>(null)

    const languagesSelectorRef = useRef<HTMLDivElement>(null)

    const { width: languagesSelectorWidth = 0 } = useResizeObserver<HTMLDivElement>({ ref: languagesSelectorRef })

    const headerActionButtonsRef = useRef<HTMLDivElement>(null)

    const { width: headerActionButtonsWidth = 0 } = useResizeObserver<HTMLDivElement>({ ref: headerActionButtonsRef })

    const containerRef = useRef<HTMLDivElement>(null)
    const editorContainerRef = useRef<HTMLDivElement>(null)
    const translatedContainerRef = useRef<HTMLDivElement>(null)

    const translatedContentRef = useRef<HTMLDivElement>(null)

    const actionButtonsRef = useRef<HTMLDivElement>(null)

    const hasActivateAction = activateAction !== undefined
    const [displayedActionsMaxCount, setDisplayedActionsMaxCount] = useState(4)

    useLayoutEffect(() => {
        const handleResize = () => {
            const headerElem = headerRef.current
            // While the settings are open the header is hidden and measures 0 wide. Keep the
            // current layout instead of collapsing it and rebuilding it on the way back (#2002).
            if (!headerElem || headerWidth === 0 || headerElem.getClientRects().length === 0) {
                return
            }
            const logoWithTextElem = logoWithTextRef.current
            const activateActionElem = headerElem.querySelector('.__yetone-activate-action')
            if (hasActivateAction && !activateActionElem) {
                return
            }
            const paddingWidth = 32
            const logoWidth = showLogo ? 131 : 0
            const iconWidth = 32
            const iconWithTextWidth = activateActionElem ? activateActionElem.clientWidth : 105
            const iconGap = 5
            let count = Math.floor(
                (headerWidth -
                    paddingWidth -
                    logoWidth -
                    languagesSelectorWidth -
                    10 -
                    iconWithTextWidth * (hasActivateAction ? 1 : 0)) /
                    (iconGap + iconWidth)
            )
            count = hasActivateAction ? count + 1 : count
            if (count <= 0) {
                logoWithTextElem?.hideText()
            } else {
                logoWithTextElem?.showText()
            }
            setDisplayedActionsMaxCount(Math.min(Math.max(count, 1), 7))
        }

        const timer = setTimeout(() => handleResize(), 300)

        return () => {
            clearTimeout(timer)
        }
    }, [hasActivateAction, headerWidth, languagesSelectorWidth, headerActionButtonsWidth, showLogo])

    const actions = useLiveQuery(() => actionService.list(), [refreshActionsFlag])

    useEffect(() => {
        if (!activateAction) {
            return
        }
        if (!actions) {
            return
        }
        setActivateAction(
            actions.find((action) =>
                action.id !== undefined ? action.id === activateAction.id : action.mode === activateAction.mode
            )
        )
    }, [actions, activateAction])

    const [displayedActions, setDisplayedActions] = useState<Action[]>([])
    const [hiddenActions, setHiddenActions] = useState<Action[]>([])

    useEffect(() => {
        if (!actions) {
            setDisplayedActions([])
            setHiddenActions([])
            return
        }
        let displayedActions = actions.slice(0, displayedActionsMaxCount)
        let hiddenActions = actions.slice(displayedActionsMaxCount)
        if (!displayedActions.find((action) => action.id === activateAction?.id)) {
            const activatedAction = actions.find((a) => a.id === activateAction?.id)
            if (activatedAction) {
                const lastDisplayedAction = displayedActions[displayedActions.length - 1]
                if (lastDisplayedAction) {
                    displayedActions = displayedActions.slice(0, displayedActions.length - 1)
                    hiddenActions = [lastDisplayedAction, ...hiddenActions]
                }
                displayedActions.push(activatedAction)
                hiddenActions = hiddenActions.filter((a) => a.id !== activatedAction.id)
            }
        }
        setDisplayedActions(displayedActions)
        setHiddenActions(hiddenActions)
    }, [actions, activateAction?.id, displayedActionsMaxCount])

    const isTranslate = currentTranslateMode === 'translate'
    useEffect(() => {
        if (!isTranslate) {
            setSelectedWord('')
            return undefined
        }
        const editor = editorRef.current
        if (!editor) {
            return undefined
        }
        const onCompositionStart = () => {
            isCompositing.current = true
        }
        const onCompositionEnd = () => {
            isCompositing.current = false
        }
        const onMouseUp = () => {
            if (editor.selectionStart === 0 && editor.selectionEnd === editor.value.length) {
                setSelectedWord('')
                return
            }
            const selectedWord_ = editor.value.substring(editor.selectionStart, editor.selectionEnd).trim()
            setSelectedWord(selectedWord_)
            if (selectedWord_) {
                setHighlightWords([])
            }
        }
        const onBlur = onMouseUp

        editor.addEventListener('compositionstart', onCompositionStart)
        editor.addEventListener('compositionend', onCompositionEnd)
        editor.addEventListener('mouseup', onMouseUp)
        editor.addEventListener('blur', onBlur)

        return () => {
            editor.removeEventListener('compositionstart', onCompositionStart)
            editor.removeEventListener('compositionend', onCompositionEnd)
            editor.removeEventListener('mouseup', onMouseUp)
            editor.removeEventListener('blur', onBlur)
        }
    }, [isTranslate])

    const { theme, themeType } = useTheme()
    // The stock dark theme fills a primary button near-white, which glares at night (#1984).
    const quietPrimaryButtonStyle =
        themeType === 'dark'
            ? {
                  'backgroundColor': 'rgba(255, 255, 255, 0.2)',
                  'color': theme.colors.contentPrimary,
                  ':hover': { backgroundColor: 'rgba(255, 255, 255, 0.26)' },
                  ':active': { backgroundColor: 'rgba(255, 255, 255, 0.32)' },
              }
            : undefined

    // The footer's icon buttons share the dimmer tone of the other icon buttons (#1992).
    const footerIconButtonStyle = {
        'zIndex': 1003,
        'color': theme.colors.contentSecondary,
        ':hover': {
            color: theme.colors.contentPrimary,
            backgroundColor: themeType === 'dark' ? 'rgba(255, 255, 255, 0.08)' : 'rgba(0, 0, 0, 0.05)',
        },
    }

    const styles = useStyles({
        theme,
        themeType,
        isDesktopApp: isDesktopApp(),
        showLogo,
    })
    const [isLoading, setIsLoading] = useState(false)
    const [editableText, setEditableText] = useState('')
    const [tokenCount, setTokenCount] = useState(0)
    const [translatedText, setTranslatedText] = useState('')
    const [translatedLines, setTranslatedLines] = useState<string[]>([])
    const [speakingOutputRange, setSpeakingOutputRange] = useState<[number, number]>()
    const [isWordMode, setIsWordMode] = useState(false)
    const isWordModeRef = useRef(false)
    const [isCollectedWord, setIsCollectedWord] = useState(false)
    // eslint-disable-next-line @typescript-eslint/no-unused-vars
    const [isAutoCollectOn, setIsAutoCollectOn] = useState(
        settings.autoCollect === undefined ? false : settings.autoCollect
    )

    useEffect(() => {
        setStoreTranslatedText(translatedText)
        // The commit that first puts characters on screen closes the
        // submit->visible gap of the latency trace (see ../perf).
        if (translatedText) {
            markPerfOnce('paint')
        }
    }, [translatedText])

    useEffect(() => {
        setStoreIsTranslating(isLoading)
    }, [isLoading])

    const [translateDeps, setTranslateDeps] = useState<{
        sourceLang?: LangCode
        targetLang?: LangCode
        text: string
        action?: Action
        provider?: Provider
        engineModel?: string
    }>({
        sourceLang: undefined,
        targetLang: undefined,
        text: '',
        action: undefined,
        provider: undefined,
        engineModel: undefined,
    })

    const translateDepsRef = useRef(translateDeps)
    useEffect(() => {
        translateDepsRef.current = translateDeps
    }, [translateDeps])

    // Streamed tokens are buffered and flushed on a timer: re-rendering the
    // whole result on every token is a >100ms long task for long texts,
    // which freezes the UI and makes clicks unresponsive. The very first token
    // bypasses the buffer, because holding it back for the coalescing window is
    // pure added latency exactly where users notice it most.
    const streamBufferRef = useRef('')
    const streamFlushTimerRef = useRef<number | null>(null)
    const hasPaintedFirstTokenRef = useRef(false)
    const resetStreamBuffer = useCallback(() => {
        streamBufferRef.current = ''
        hasPaintedFirstTokenRef.current = false
        if (streamFlushTimerRef.current !== null) {
            window.clearTimeout(streamFlushTimerRef.current)
            streamFlushTimerRef.current = null
        }
    }, [])

    const targetLangRef = useRef<LangCode | undefined>(undefined)

    const getTranslateDeps = useCallback(
        async function (text: string, action: Action): Promise<typeof translateDeps> {
            const newSourceLang = await detectLang(text)
            setSourceLang(newSourceLang)
            // Compute the new deps directly from refs instead of resolving a
            // promise inside setState updaters: updaters only run when React
            // renders, and a throttled background page defers renders long
            // enough that such a promise never settles - which silently
            // swallowed submits.
            const isTranslate = action.mode === 'translate'
            const currentTargetLang = targetLangRef.current
            const newTargetLang = (() => {
                if (
                    isTranslate &&
                    (!stopAutomaticallyChangeTargetLang.current || newSourceLang === currentTargetLang)
                ) {
                    return pickTranslateAutoTargetLang(
                        newSourceLang,
                        settings?.defaultTargetLanguage,
                        settings?.writingTargetLanguage
                    )
                }
                if (!currentTargetLang) {
                    if (settings?.defaultTargetLanguage) {
                        return settings.defaultTargetLanguage as LangCode
                    }
                    return newSourceLang
                }
                return currentTargetLang
            })()
            setTargetLang(newTargetLang)
            return {
                ...translateDepsRef.current,
                sourceLang: newSourceLang,
                targetLang: newTargetLang,
                text,
            }
        },
        [settings.defaultTargetLanguage, settings.writingTargetLanguage]
    )

    const { externalOriginalText } = useTranslatorStore()

    useEffect(() => {
        if (externalOriginalText === undefined) {
            return
        }
        setActivateAction((action) => {
            if (!action) {
                setTranslateDeps((v) => {
                    return {
                        ...v,
                        text: externalOriginalText,
                    }
                })
                return action
            }
            setEditableText(externalOriginalText)
            getTranslateDeps(externalOriginalText, action).then((v) => {
                setTranslateDeps(v)
            })
            return action
        })
        setSelectedWord('')
        setHighlightWords([])
    }, [externalOriginalText, getTranslateDeps, props.uuid])

    useEffect(() => {
        setEditableText(translateDeps.text)
    }, [translateDeps.text])

    useLazyEffect(
        () => {
            ;(async () => {
                // use dynamic import to reduce bundle size
                const { countTokens } = await import('../token')
                setTokenCount(countTokens(editableText, settings?.apiModel))
            })()
        },
        [editableText],
        500
    )

    const checkWordCollection = useCallback(async () => {
        try {
            const item = await vocabularyService.getItem(editableText.trim())
            if (item) {
                await vocabularyService.putItem({
                    ...item,
                    reviewCount: item.reviewCount + 1,
                })
                setIsCollectedWord(true)
            } else {
                setIsCollectedWord(false)
            }
        } catch (e) {
            console.error(e)
        }
    }, [editableText])

    useEffect(() => {
        setTranslatedLines(translatedText.split('\n'))
    }, [translatedText])
    useEffect(() => {
        isWordModeRef.current = isWordMode
    }, [isWordMode])
    const [errorMessage, setErrorMessage] = useState('')
    // Emit streaming translation to inline lookup window (desktop only). A request is over once it
    // has stopped loading, with or without text: one that fails or answers nothing must stop the
    // popup's spinner too, and the popup shows the error, since the main window is hidden (#1938).
    const inlineLookupLoadedRef = useRef(false)
    useEffect(() => {
        if (!isDesktopApp()) return
        if (isLoading) {
            inlineLookupLoadedRef.current = true
        }
        const done = !isLoading && (inlineLookupLoadedRef.current || translatedText !== '' || errorMessage !== '')
        if (done) {
            // The next request starts fresh: a render between two requests is not an end.
            inlineLookupLoadedRef.current = false
        }
        import('@tauri-apps/api/event').then(({ emitTo }) => {
            emitTo('inline_lookup', 'translated-text-chunk', { text: translatedText, done, error: errorMessage })
        })
    }, [translatedText, isLoading, errorMessage])
    const startLoading = useCallback(() => {
        setIsLoading(true)
    }, [])
    const stopLoading = useCallback(() => {
        setIsLoading(false)
    }, [])
    const [sourceLang, setSourceLang] = useState<LangCode>('en')
    const [targetLang, setTargetLang] = useState<LangCode>()
    useEffect(() => {
        targetLangRef.current = targetLang
    }, [targetLang])
    const stopAutomaticallyChangeTargetLang = useRef(false)

    useEffect(() => {
        if (!activateAction) {
            return
        }

        getTranslateDeps(editorRef.current?.value ?? '', activateAction).then((newTranslateDeps) => {
            setTranslateDeps({
                ...newTranslateDeps,
                action: activateAction,
            })
        })
    }, [activateAction, getTranslateDeps])

    const [actionStr, setActionStr] = useState('')

    useEffect(() => {
        const editor = editorRef.current
        if (!editor) return
        editor.dir = getLangConfig(sourceLang).direction
    }, [sourceLang, actionStr])

    // The result is in the target language, so its panel follows the target direction. Polishing
    // rewrites the text in its own language, so there the panel follows the source direction.
    const translatedLanguageDirection = useMemo(() => {
        const resultLang =
            translateDeps.action?.mode === 'polishing'
                ? translateDeps.sourceLang ?? sourceLang
                : translateDeps.targetLang ?? targetLang ?? sourceLang
        return getLangConfig(resultLang).direction
    }, [sourceLang, targetLang, translateDeps.action?.mode, translateDeps.sourceLang, translateDeps.targetLang])

    const { collectedWordTotal, setCollectedWordTotal } = useCollectedWordTotal()

    useEffect(() => {
        const popupCardInnerContainer: HTMLDivElement | null | undefined = document
            .querySelector(`#${containerID}`)
            ?.shadowRoot?.querySelector(`#${popupCardInnerContainerId}`)

        if (!popupCardInnerContainer) {
            return
        }

        const calculateTranslatedContentMaxHeight = (): number => {
            const { innerHeight } = window
            const { height: resizedHeight, maxHeight: availableHeight } = popupCardInnerContainer.style
            const maxHeight = parseInt(resizedHeight || availableHeight) || innerHeight

            const editorHeight = editorContainerRef.current?.offsetHeight || 0
            const actionButtonsHeight = actionButtonsRef.current?.offsetHeight || 0
            const headerHeight = headerRef.current?.offsetHeight || 0
            const { paddingTop, paddingBottom } = getComputedStyle(translatedContainerRef.current as HTMLDivElement)
            const { paddingTop: containerPaddingTop, paddingBottom: containerPaddingBottom } = getComputedStyle(
                containerRef.current as HTMLDivElement
            )
            const paddingVertical =
                parseInt(paddingTop) +
                parseInt(paddingBottom) +
                parseInt(containerPaddingTop) +
                parseInt(containerPaddingBottom)

            return maxHeight - headerHeight - editorHeight - actionButtonsHeight - paddingVertical
        }

        const resizeHandle: ResizeObserverCallback = _.debounce(() => {
            // Listen for element height changes
            const $translatedContent = translatedContentRef.current
            if ($translatedContent) {
                const translatedContentMaxHeight = calculateTranslatedContentMaxHeight()
                $translatedContent.style.maxHeight = `${translatedContentMaxHeight}px`
            }
        }, 500)

        const observer = new ResizeObserver(resizeHandle)
        observer.observe(popupCardInnerContainer)
        return () => {
            observer.disconnect()
        }
    }, [showSettings])

    const [isNotLogin, setIsNotLogin] = useState(false)

    /**
     * Add or remove word from collection.
     * @param remove - Remove word from collection if true, otherwise add it to collection.
     */
    const onWordCollection = useCallback(
        async (remove: boolean) => {
            try {
                if (remove) {
                    const wordInfo = await vocabularyService.getItem(editableText.trim())
                    await vocabularyService.deleteItem(wordInfo?.word ?? '')
                    setCollectedWordTotal((t: number) => t - 1)
                    setIsCollectedWord(false)
                } else {
                    await vocabularyService.putItem({
                        word: editableText,
                        reviewCount: 1,
                        description: translatedText.slice(editableText.length + 1), // separate string after first '\n'
                        updatedAt: new Date().valueOf().toString(),
                        createdAt: new Date().valueOf().toString(),
                    })
                    setCollectedWordTotal((t: number) => t + 1)
                    setIsCollectedWord(true)
                }
            } catch (e) {
                console.error(e)
            }
        },
        [editableText, setCollectedWordTotal, translatedText]
    )

    useEffect(() => {
        setSettings({ autoCollect: isAutoCollectOn })
    }, [isAutoCollectOn])

    const autoCollect = useCallback(async () => {
        await checkWordCollection()
        if (isWordMode && isAutoCollectOn) {
            onWordCollection(false)
            console.info(`Auto collecting word: ${editableText}`)
        }
    }, [isWordMode, isAutoCollectOn, editableText, onWordCollection, checkWordCollection])

    const autoCollectRef = useRef(autoCollect)
    useEffect(() => {
        autoCollectRef.current = autoCollect
    }, [autoCollect])

    const translateText = useDeepCompareCallback(
        async (selectedWord: string, signal: AbortSignal) => {
            if (skipNextTranslateRef.current) {
                skipNextTranslateRef.current = false
                // The effect cleanup aborts the previous run, and the aborted
                // run returns before its finally clears the loading state - it
                // relies on this run taking the state over. A bail out here
                // must therefore clear it, or the spinner never stops.
                stopLoading()
                return
            }
            translationIDRef.current += 1
            if (translationIDRef.current > 1024) {
                translationIDRef.current = 0
            }
            const translationID = translationIDRef.current
            const { text, sourceLang, targetLang, action } = translateDeps
            if (!text || !sourceLang || !targetLang || !action) {
                stopLoading()
                return
            }
            setShowWordbookButtons(false)
            const actionMode = action.mode
            const actionStrItem = actionMode
                ? actionStrItems[actionMode]
                : {
                      beforeStr: 'Processing...',
                      afterStr: 'Processed',
                  }
            const persistHistory = async (resultText: string) => {
                if (!resultText || !resultText.trim()) {
                    return
                }
                if (
                    !translateDeps.text ||
                    !translateDeps.sourceLang ||
                    !translateDeps.targetLang ||
                    !translateDeps.action
                ) {
                    return
                }
                const dedupeKey = `${translateDeps.text}__${resultText}__${translateDeps.sourceLang}__${
                    translateDeps.targetLang
                }__${translateDeps.action.id ?? translateDeps.action.mode ?? ''}`
                if (lastHistoryKeyRef.current === dedupeKey) {
                    return
                }
                try {
                    if (historyEntryIdRef.current !== null) {
                        await historyService.update(historyEntryIdRef.current, {
                            translatedText: resultText,
                            tokenCount,
                        })
                    } else {
                        const history = await historyService.create({
                            text: translateDeps.text,
                            translatedText: resultText,
                            sourceLang: translateDeps.sourceLang,
                            targetLang: translateDeps.targetLang,
                            actionId: translateDeps.action.id,
                            actionName: translateDeps.action.name,
                            actionMode: translateDeps.action.mode,
                            provider: translateDeps.provider ?? settingsRef.current.provider,
                            engineModel: translateDeps.engineModel ?? settingsRef.current.apiModel,
                            wordMode: isWordModeRef.current,
                            tokenCount,
                        })
                        historyEntryIdRef.current = history.id ?? null
                    }
                    lastHistoryKeyRef.current = dedupeKey
                } catch (error) {
                    console.error('Failed to persist history', error)
                }
            }
            // One trace per submit. It is closed with the trace object rather
            // than "whatever trace is active", because an aborted request can
            // settle after the next translation already started its own.
            let activeTrace: ReturnType<typeof beginPerfTrace> | undefined
            const finishTrace = (reason: string) => {
                if (!activeTrace) {
                    return
                }
                finishPerfTrace(reason, { trace: activeTrace })
                activeTrace = undefined
            }
            const beforeTranslate = () => {
                historyEntryIdRef.current = null
                lastHistoryKeyRef.current = null
                // Everything from the user's submit to the first painted
                // character is measured as one trace, so the next "why is this
                // slow?" question is answered by data instead of guesses.
                activeTrace = beginPerfTrace('translate', {
                    mode: actionMode,
                    provider: action.provider || translateDeps.provider || settingsRef.current.provider,
                    target: translateDeps.targetLang,
                    chars: text.length,
                })
                let actionStr = actionStrItem.beforeStr
                if (actionMode === 'translate' && sourceLang === targetLang) {
                    actionStr = 'Polishing...'
                }
                setActionStr(actionStr)
                resetStreamBuffer()
                setTranslatedText('')
                setErrorMessage('')
                startLoading()
            }
            const afterTranslate = (reason: string) => {
                stopLoading()
                if (reason !== 'stop' && reason !== 'eos' && reason !== 'end_turn') {
                    if (reason === 'length' || reason === 'max_tokens') {
                        toast(t('Chars Limited'), {
                            duration: 5000,
                            icon: '😥',
                        })
                    } else {
                        setActionStr((actionStr_) => {
                            let errMsg = `${actionStr_} failed, finish_reason: ${reason}`
                            if (reason === 'content_filter') {
                                errMsg = `很抱歉！由于您使用的 LLM 有敏感词限制，很不幸这个请求已经触发了敏感词，请您接受这个结果。`
                            }
                            setErrorMessage(errMsg)
                            return 'Error'
                        })
                    }
                } else {
                    let actionStr = actionStrItem.afterStr
                    if (actionMode === 'translate' && sourceLang === targetLang) {
                        actionStr = 'Polished'
                    }
                    setActionStr(actionStr)
                    autoCollectRef.current()
                }
            }
            beforeTranslate()
            const currentSettings = settingsRef.current
            const effectiveProvider = action.provider || translateDeps.provider || currentSettings.provider
            const resolveGlobalModelForProvider = (provider: Provider): string => {
                if (provider === 'Claude') {
                    return currentSettings.claudeAPIModel === CUSTOM_MODEL_ID
                        ? currentSettings.claudeCustomModelName ?? ''
                        : currentSettings.claudeAPIModel ?? ''
                }
                if (provider === 'Gemini') {
                    return normalizeModelId(currentSettings.geminiAPIModel ?? '')
                }
                if (provider === 'MiniMax') {
                    return currentSettings.miniMaxAPIModel ?? ''
                }
                return ''
            }
            const effectiveModel = action.apiModel
                ? effectiveProvider === 'Gemini'
                    ? normalizeModelId(action.apiModel)
                    : action.apiModel
                : action.provider && action.provider !== translateDeps.provider
                ? resolveGlobalModelForProvider(action.provider)
                : effectiveProvider === 'Gemini'
                ? normalizeModelId(translateDeps.engineModel ?? '')
                : translateDeps.engineModel ?? ''
            const thinkingCacheKey = buildTranslationThinkingCacheKey(
                action,
                effectiveProvider,
                effectiveModel,
                currentSettings
            )
            const cachedKey = `translate:${effectiveProvider}:${effectiveModel}:${thinkingCacheKey}:${action.id}:${action.rolePrompt}:${action.commandPrompt}:${action.outputRenderingFormat}:${sourceLang}:${targetLang}:${text}:${selectedWord}:${translationFlag}`
            const cachedValue = cache.get(cachedKey)
            if (cachedValue) {
                const cachedText = cachedValue as string
                afterTranslate('stop')
                setTranslatedText(cachedText)
                finishTrace('cache-hit')
                void persistHistory(cachedText)
                return
            }
            let isStopped = false
            try {
                // console.debug('translate', sourceLang, targetLang, text)
                await translate({
                    action,
                    signal,
                    text,
                    selectedWord,
                    detectFrom: sourceLang,
                    detectTo: targetLang,
                    onStatusCode: (statusCode) => {
                        setIsNotLogin(statusCode === 401 || statusCode === 403 || statusCode === 422)
                    },
                    onMessage: async (message) => {
                        if (!message.content) {
                            return
                        }
                        setIsWordMode(message.isWordMode)
                        if (message.isFullText) {
                            resetStreamBuffer()
                            setTranslatedText(message.content)
                            return
                        }
                        streamBufferRef.current += message.content
                        if (streamFlushTimerRef.current !== null) {
                            return
                        }
                        const flush = () => {
                            streamFlushTimerRef.current = null
                            if (signal.aborted) {
                                return
                            }
                            const chunk = streamBufferRef.current
                            streamBufferRef.current = ''
                            setTranslatedText((translatedText) => translatedText + chunk)
                        }
                        // The first token is shown as soon as it arrives; only
                        // the following ones are coalesced. Waiting 120ms to
                        // "reduce renders" on the first token was pure added
                        // time-to-first-character.
                        if (!hasPaintedFirstTokenRef.current) {
                            hasPaintedFirstTokenRef.current = true
                            flush()
                            return
                        }
                        streamFlushTimerRef.current = window.setTimeout(flush, 120)
                    },
                    onFinish: (reason) => {
                        const pending = streamBufferRef.current
                        resetStreamBuffer()
                        afterTranslate(reason)
                        setTranslatedText((translatedText) => {
                            const result = translatedText + pending
                            cache.set(cachedKey, result)
                            void persistHistory(result)
                            return result
                        })
                        finishTrace(reason)
                    },
                    onError: (error) => {
                        setActionStr('Error')
                        setErrorMessage(error)
                    },
                })
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
            } catch (error: any) {
                // if error is a AbortError then ignore this error
                if (error.name === 'AbortError') {
                    isStopped = true
                    finishTrace('aborted')
                    return
                }
                setActionStr('Error')
                setErrorMessage((error as Error).toString())
                finishTrace('error')
            } finally {
                // An engine that ends its stream without a finish reason still
                // gets its trace reported instead of lingering as active.
                finishTrace('closed')
                if (!isStopped && translationID === translationIDRef.current) {
                    stopLoading()
                    isStopped = true
                }
            }
        },
        [translateDeps, translationFlag, startLoading, stopLoading, t]
    )

    const translateControllerRef = useRef<AbortController | null>(null)
    useEffect(() => {
        translateControllerRef.current = new AbortController()
        const { signal } = translateControllerRef.current
        translateText(selectedWord, signal)
        return () => {
            translateControllerRef.current?.abort()
        }
    }, [translateText, selectedWord])

    const handleHistoryRestore = useCallback(
        (item: HistoryItem) => {
            const matchedAction =
                actions?.find((action) => action.id === item.actionId) ??
                actions?.find((action) => action.mode && action.mode === item.actionMode)
            if (matchedAction) {
                setActivateAction(matchedAction)
            }
            historyEntryIdRef.current = item.id ?? null
            lastHistoryKeyRef.current = null
            setSourceLang(item.sourceLang)
            setTargetLang(item.targetLang)
            setEditableText(item.text)
            setTranslatedText(item.translatedText)
            setActionStr('')
            setErrorMessage('')
            setShowWordbookButtons(false)
            setSelectedWord('')
            setHighlightWords([])
            const prev = translateDepsRef.current
            const nextAction = matchedAction ?? prev.action
            const providerFromHistory = isProviderValue(item.provider) ? item.provider : undefined
            const next = {
                ...prev,
                text: item.text,
                sourceLang: item.sourceLang,
                targetLang: item.targetLang,
                action: nextAction,
                provider: providerFromHistory ?? prev.provider ?? settings.provider,
                engineModel: item.engineModel ?? prev.engineModel,
            }
            // Only arm the skip flag when the deps actually changed: if they
            // are deep-equal, the translate effect never re-runs, the flag is
            // never consumed, and it would silently swallow the user's next
            // submit instead.
            skipNextTranslateRef.current = JSON.stringify(prev) !== JSON.stringify(next)
            setTranslateDeps(next)
        },
        [actions, settings.provider, setActivateAction]
    )

    useEffect(() => {
        if (!isDesktopApp()) {
            return
        }
        let unlistenHistory: UnlistenFn | undefined
        listen<HistoryItem>('history:restore', ({ payload }) => {
            handleHistoryRestore(payload)
        }).then((cb) => {
            unlistenHistory = cb
        })
        return () => {
            unlistenHistory?.()
        }
    }, [handleHistoryRestore])

    // ---- Browser-like back/forward navigation ----
    // Drilling into a word's details from the hover card replaces the whole
    // view, so it needs an undo. Every translation view is an entry in a
    // bounded in-memory stack; back/forward restores the cached result
    // instead of paying for a re-translation. Persistence across sessions is
    // the History window's job, not this stack's.
    const navStackRef = useRef<INavigationEntry[]>([])
    const navIndexRef = useRef(-1)
    const [navCan, setNavCan] = useState({ back: false, forward: false })
    const syncNavCan = useCallback(() => {
        setNavCan({
            back: navIndexRef.current > 0,
            forward: navIndexRef.current < navStackRef.current.length - 1,
        })
    }, [])

    const currentNavView = useCallback((): Omit<INavigationEntry, 'translatedText' | 'isWordMode'> | undefined => {
        const deps = translateDepsRef.current
        if (!deps.text || !deps.sourceLang || !deps.targetLang || !deps.action) {
            return undefined
        }
        return {
            text: deps.text,
            sourceLang: deps.sourceLang,
            targetLang: deps.targetLang,
            actionId: deps.action.id,
            actionMode: deps.action.mode,
            provider: deps.provider,
            engineModel: deps.engineModel,
        }
    }, [])

    const isSameNavView = useCallback(
        (
            entry: INavigationEntry | undefined,
            view: Omit<INavigationEntry, 'translatedText' | 'isWordMode'>
        ): entry is INavigationEntry =>
            !!entry &&
            entry.text === view.text &&
            entry.sourceLang === view.sourceLang &&
            entry.targetLang === view.targetLang &&
            entry.actionId === view.actionId &&
            entry.actionMode === view.actionMode,
        []
    )

    // A translation starting on a view that is not the current stack entry is
    // a navigation (word drill-down, new submit, language change, ...):
    // truncate the forward branch and push it, like a browser address-bar
    // navigation. Re-translating the current view updates it in place.
    useEffect(() => {
        if (!isLoading) {
            return
        }
        const view = currentNavView()
        if (!view) {
            return
        }
        const stack = navStackRef.current
        if (isSameNavView(stack[navIndexRef.current], view)) {
            return
        }
        stack.splice(navIndexRef.current + 1)
        stack.push({ ...view, translatedText: '', isWordMode: false })
        if (stack.length > 50) {
            stack.shift()
        }
        navIndexRef.current = stack.length - 1
        syncNavCan()
    }, [isLoading, currentNavView, isSameNavView, syncNavCan])

    // Once the current view's translation settles, cache the result on its
    // stack entry so coming back to it later is instant and free.
    useEffect(() => {
        if (isLoading || errorMessage || !translatedText) {
            return
        }
        const view = currentNavView()
        if (!view) {
            return
        }
        const entry = navStackRef.current[navIndexRef.current]
        if (!isSameNavView(entry, view)) {
            return
        }
        entry.translatedText = translatedText
        entry.isWordMode = isWordModeRef.current
    }, [isLoading, translatedText, errorMessage, currentNavView, isSameNavView])

    const applyNavEntry = useCallback(
        (entry: INavigationEntry) => {
            // Navigating away from a still-streaming view: drop the stream.
            translateControllerRef.current?.abort()
            stopLoading()
            const matchedAction =
                actions?.find((action) => action.id === entry.actionId) ??
                actions?.find((action) => action.mode && action.mode === entry.actionMode)
            if (matchedAction) {
                setActivateAction(matchedAction)
            }
            historyEntryIdRef.current = null
            lastHistoryKeyRef.current = null
            setSourceLang(entry.sourceLang)
            setTargetLang(entry.targetLang)
            setEditableText(entry.text)
            setTranslatedText(entry.translatedText)
            setIsWordMode(entry.isWordMode)
            setActionStr('')
            setErrorMessage('')
            setShowWordbookButtons(false)
            setSelectedWord('')
            setHighlightWords([])
            const prev = translateDepsRef.current
            const next = {
                ...prev,
                text: entry.text,
                sourceLang: entry.sourceLang,
                targetLang: entry.targetLang,
                action: matchedAction ?? prev.action,
                provider: entry.provider ?? prev.provider,
                engineModel: entry.engineModel ?? prev.engineModel,
            }
            const depsChanged = JSON.stringify(prev) !== JSON.stringify(next)
            // An entry with a cached result restores silently (same skip
            // mechanism as handleHistoryRestore, with the same only-arm-when-
            // consumed guard); an entry whose translation never finished
            // (the user navigated away mid-stream) reloads like a browser
            // reloads an unfinished page.
            skipNextTranslateRef.current = depsChanged && entry.translatedText !== ''
            setTranslateDeps(next)
            if (!depsChanged && entry.translatedText === '') {
                forceTranslate()
            }
        },
        [actions, setActivateAction, stopLoading, forceTranslate]
    )

    const goBack = useCallback(() => {
        if (navIndexRef.current <= 0) {
            return
        }
        navIndexRef.current -= 1
        applyNavEntry(navStackRef.current[navIndexRef.current])
        syncNavCan()
    }, [applyNavEntry, syncNavCan])

    const goForward = useCallback(() => {
        if (navIndexRef.current >= navStackRef.current.length - 1) {
            return
        }
        navIndexRef.current += 1
        applyNavEntry(navStackRef.current[navIndexRef.current])
        syncNavCan()
    }, [applyNavEntry, syncNavCan])

    const goBackRef = useRef(goBack)
    const goForwardRef = useRef(goForward)
    useEffect(() => {
        goBackRef.current = goBack
        goForwardRef.current = goForward
    }, [goBack, goForward])

    // Cmd/Ctrl+[ and ], plus the mouse side buttons, like a browser.
    useEffect(() => {
        const onKeyDown = (event: KeyboardEvent) => {
            if (!(event.metaKey || event.ctrlKey) || event.shiftKey || event.altKey) {
                return
            }
            if (event.key === '[') {
                event.preventDefault()
                goBackRef.current()
            } else if (event.key === ']') {
                event.preventDefault()
                goForwardRef.current()
            }
        }
        const onMouseUp = (event: MouseEvent) => {
            if (event.button === 3) {
                event.preventDefault()
                goBackRef.current()
            } else if (event.button === 4) {
                event.preventDefault()
                goForwardRef.current()
            }
        }
        document.addEventListener('keydown', onKeyDown)
        document.addEventListener('mouseup', onMouseUp)
        return () => {
            document.removeEventListener('keydown', onKeyDown)
            document.removeEventListener('mouseup', onMouseUp)
        }
    }, [])

    useEffect(() => {
        if (!props.defaultShowSettings) {
            return
        }
        if (!settings) {
            return
        }
        if (settings.provider === 'OpenAI' && !settings.apiKeys) {
            setShowSettings(true)
            return
        }
        if (settings.provider === 'Azure' && !settings.azureAPIKeys) {
            setShowSettings(true)
            return
        }
        if (settings.provider === 'ChatGPT' && !settings.chatgptModel) {
            setShowSettings(true)
            return
        }
        if (settings.provider === 'MiniMax' && !settings.miniMaxAPIKey) {
            setShowSettings(true)
            return
        }
        if (settings.provider === 'Moonshot' && !settings.moonshotAPIKey) {
            setShowSettings(true)
            return
        }
        if (settings.provider === 'Groq' && !settings.groqAPIKey) {
            setShowSettings(true)
            return
        }
    }, [props.defaultShowSettings, setShowSettings, settings])

    const [isOCRProcessing, setIsOCRProcessing] = useState(false)
    const [showOCRProcessing, setShowOCRProcessing] = useState(false)

    useEffect(() => {
        if (isOCRProcessing) {
            setShowOCRProcessing(true)
            return
        }
        const timer = setTimeout(() => {
            setShowOCRProcessing(false)
        }, 1500)
        return () => {
            clearTimeout(timer)
        }
    }, [isOCRProcessing])

    useEffect(() => {
        if (!isTauri()) {
            return
        }
        let unlisten: (() => void) | undefined = undefined
        ;(async () => {
            unlisten = await listen('tauri://file-drop', async (e: Event<string>) => {
                if (e.payload.length !== 1) {
                    alert('Only one file can be uploaded at a time.')
                    return
                }

                const filePath = e.payload[0]

                if (!filePath) {
                    return
                }

                const fileExtension = filePath.split('.').pop()?.toLowerCase() || ''
                if (!['jpg', 'jpeg', 'png', 'gif'].includes(fileExtension)) {
                    alert('invalid file type')
                    return
                }

                const binaryFile = await readFile(filePath)

                const file = new Blob([binaryFile.buffer], {
                    type: `image/${fileExtension}`,
                })

                const fileSize = file.size / 1024 / 1024
                if (fileSize > 1) {
                    alert('File size must be less than 1MB')
                    return
                }

                setTranslateDeps((v) => {
                    return {
                        ...v,
                        text: '',
                    }
                })
                setIsOCRProcessing(true)

                // Create the worker only after validation and always
                // terminate it: leaked Tesseract workers keep pumping
                // messages and pile up listeners, dragging the whole UI.
                const worker = await createWorker()
                try {
                    await worker.loadLanguage('eng+chi_sim+chi_tra+jpn+rus+kor')
                    await worker.initialize('eng+chi_sim+chi_tra+jpn+rus+kor')

                    const { data } = await worker.recognize(file)

                    if (activateAction) {
                        const newTranslateDeps = await getTranslateDeps(data.text, activateAction)

                        setTranslateDeps(newTranslateDeps)
                    }
                } finally {
                    setIsOCRProcessing(false)
                    await worker.terminate()
                }
            })
        })()

        return () => {
            unlisten?.()
        }
    }, [activateAction, getTranslateDeps])

    const onDrop = async (acceptedFiles: File[]) => {
        if (acceptedFiles.length !== 1) {
            alert('Only one file can be uploaded at a time.')
            return
        }

        const file = acceptedFiles[0]
        if (!file.type.startsWith('image/')) {
            alert('invalid file type')
            return
        }

        const fileSize = file.size / (1024 * 1024)
        if (fileSize > 1) {
            alert('File size must be less than 1MB')
            return
        }

        setTranslateDeps((v) => {
            return {
                ...v,
                text: '',
            }
        })
        setIsOCRProcessing(true)

        // Create the worker only after validation and always terminate it:
        // leaked Tesseract workers keep pumping messages and pile up
        // listeners, dragging the whole UI.
        const worker = await createWorker()
        try {
            await worker.loadLanguage('eng+chi_sim+chi_tra+jpn+rus+kor')
            await worker.initialize('eng+chi_sim+chi_tra+jpn+rus+kor')

            const { data } = await worker.recognize(file)

            if (activateAction) {
                const newTranslateDeps = await getTranslateDeps(data.text, activateAction)
                setTranslateDeps(newTranslateDeps)
            }
        } finally {
            setIsOCRProcessing(false)
            await worker.terminate()
        }
    }

    const onCsvExport = async () => {
        try {
            const words = await vocabularyService.listItems()
            await exportToCsv<VocabularyItem>(`nextai-translator-collection-${new Date().valueOf()}`, words)
            if (isDesktopApp()) {
                toast(t('CSV file saved on Desktop'), {
                    duration: 5000,
                    icon: '👏',
                })
            }
        } catch (e) {
            console.error(e)
        }
    }

    const editableTextSpeakingIconRef = useRef<HTMLDivElement>(null)

    const clearTranslation = () => {
        setTranslatedText('')
        setTranslateDeps((v) => {
            return {
                ...v,
                text: '',
            }
        })
    }

    const clearInput = () => {
        setEditableText('')
        clearTranslation()
        editorRef.current?.focus()
    }

    useEffect(() => {
        if (selectedWord === '' || settings?.readSelectedWordsFromInputElementsText === false) {
            return
        }
        console.debug('speak selected word', selectedWord)
        editableTextSpeakingIconRef.current?.click()
    }, [selectedWord, settings.readSelectedWordsFromInputElementsText])

    const enableVocabulary = !isUserscript()

    const handleStopGenerating = () => {
        translateControllerRef.current?.abort('stop')
        stopLoading()
        setActionStr('Stopped')
    }

    const handleInsertTranslatedText = useCallback(async () => {
        if (!translatedText || !isTauri()) {
            return
        }
        try {
            const { commands } = await import('@/tauri/bindings')
            await commands.insertTranslationIntoPreviousInput(translatedText)
            toast(t('Inserted into previous input'), {
                icon: '✅',
                duration: 2000,
            })
        } catch (error) {
            console.error(error)
            toast(t('Failed to insert into previous input'), {
                icon: '⚠️',
                duration: 3000,
            })
        }
    }, [t, translatedText])

    const handleOpenWordDetails = useCallback(
        async (word: string) => {
            const translateAction = actions?.find((action) => action.mode === 'translate') ?? activateAction
            if (!translateAction) {
                return
            }
            setSelectedWord('')
            setHighlightWords([])
            setVocabularyType('hide')
            setShowSettings(false)
            setEditableText(word)
            if (translateAction.id !== activateAction?.id || translateAction.mode !== activateAction?.mode) {
                setActivateAction(translateAction)
            }
            const newTranslateDeps = await getTranslateDeps(word, translateAction)
            setTranslateDeps({
                ...newTranslateDeps,
                action: translateAction,
            })
            editorRef.current?.focus()
        },
        [actions, activateAction, getTranslateDeps, setShowSettings]
    )

    const renderHoverableText = useCallback((text: string) => <HoverableText>{text}</HoverableText>, [])

    // Window-level keyboard shortcut for "Insert into previous input"
    // — ⇧⌘↩ on macOS, Ctrl+Shift+Enter elsewhere. Mirrors the toolbar button.
    useEffect(() => {
        if (!isTauri()) {
            return
        }
        const handler = (e: KeyboardEvent) => {
            const accel = isMacOS ? e.metaKey : e.ctrlKey
            if (!accel || !e.shiftKey) {
                return
            }
            if (e.key !== 'Enter') {
                return
            }
            if (!translatedText) {
                return
            }
            e.preventDefault()
            e.stopPropagation()
            handleInsertTranslatedText()
        }
        document.addEventListener('keydown', handler)
        return () => {
            document.removeEventListener('keydown', handler)
        }
    }, [translatedText, handleInsertTranslatedText])

    const [isScrolledToTop, setIsScrolledToTop] = useState(false)
    const [isScrolledToBottom, setIsScrolledToBottom] = useState(false)

    useEffect(() => {
        const isOnTop = () => {
            return document.documentElement.scrollTop === 0
        }
        const isOnBottom = () => {
            const scrollTop = document.documentElement.scrollTop

            const windowHeight = window.innerHeight

            const documentHeight = document.documentElement.scrollHeight

            return scrollTop + windowHeight >= documentHeight
        }

        setIsScrolledToTop(isOnTop())
        setIsScrolledToBottom(isOnBottom())

        const onScroll = () => {
            setIsScrolledToTop(isOnTop())
            setIsScrolledToBottom(isOnBottom())
        }

        window.addEventListener('scroll', onScroll)
        window.addEventListener('resize', onScroll)
        const observer = new MutationObserver(onScroll)
        observer.observe(document.body, {
            childList: true,
            subtree: true,
        })
        return () => {
            window.removeEventListener('scroll', onScroll)
            window.removeEventListener('resize', onScroll)
            observer.disconnect()
        }
    }, [showSettings])

    const showSubmitButton = () => {
        if (activateAction?.id === undefined) {
            return false
        }

        if (translateDeps.action?.id === undefined) {
            return false
        }

        if (!editableText) {
            return false
        }

        if (editableText !== translateDeps.text) {
            return true
        }

        return false
    }

    const handleSubmit = useCallback(
        (e: React.SyntheticEvent<HTMLButtonElement> | React.KeyboardEvent<HTMLTextAreaElement>) => {
            e.preventDefault()
            e.stopPropagation()
            // An explicit submit must never be swallowed: a leftover skip
            // flag from a history restore whose deps never re-ran the
            // translate effect would silently eat this submit.
            skipNextTranslateRef.current = false
            let action = activateAction
            if (!action) {
                // The built-in translate action can be renamed or deleted, and
                // on a cold start the action list may not have loaded yet.
                action = actions?.find((a) => a.mode === 'translate') ?? actions?.[0]
                if (action) {
                    setActivateAction(action)
                }
            }
            const text = editorRef.current?.value ?? editableText
            if (!action) {
                // Bailing out here used to be completely silent.
                toast(t('No available action'), { duration: 5000, icon: '❌' })
                return
            }
            const submittedAction = action
            getTranslateDeps(text, submittedAction)
                .then((v) => {
                    // getTranslateDeps carries the previous action over, which
                    // is empty on the very first submit; without this the
                    // translate effect bails on its missing-deps guard.
                    const deps = { ...v, action: submittedAction }
                    // translateText compares deps deeply, so resubmitting
                    // unchanged content would not retrigger it; bump the
                    // translation flag (same mechanism as the Retry button)
                    // so an explicit submit always runs.
                    const unchanged = JSON.stringify(translateDepsRef.current) === JSON.stringify(deps)
                    setTranslateDeps(deps)
                    if (unchanged) {
                        forceTranslate()
                    }
                })
                .catch((error) => {
                    // A rejected language detection used to kill the submit
                    // silently; surface it instead.
                    console.error('submit failed:', error)
                    toast(String(error), { duration: 5000, icon: '❌' })
                })
        },
        [actions, activateAction, editableText, getTranslateDeps, t]
    )

    const { data: promotions, mutate: refetchPromotions } = useSWR<IPromotionResponse>(
        ['promotions', showSettings],
        fetchPromotions
    )

    useEffect(() => {
        const timer = setInterval(
            () => {
                refetchPromotions()
            },
            1000 * 60 * 10
        )
        return () => {
            clearInterval(timer)
        }
    }, [refetchPromotions])

    useEffect(() => {
        if (!isTauri()) {
            return undefined
        }
        let unlisten: UnlistenFn | undefined
        const appWindow = WebviewWindow.getCurrent()
        appWindow
            .listen('tauri://focus', () => {
                refetchPromotions()
            })
            .then((cb: UnlistenFn) => {
                unlisten = cb
            })
        return () => {
            unlisten?.()
        }
    }, [refetchPromotions])

    const [openaiAPIKeyPromotion, setOpenaiAPIKeyPromotion] = useState<IPromotionItem>()
    const [settingsHeaderPromotion, setSettingsHeaderPromotion] = useState<IPromotionItem>()

    useEffect(() => {
        choicePromotionItem(promotions?.openai_api_key).then(setOpenaiAPIKeyPromotion)
        choicePromotionItem(promotions?.settings_header).then(setSettingsHeaderPromotion)
        if (!isTauri()) {
            const timer = setInterval(() => {
                choicePromotionItem(promotions?.openai_api_key).then(setOpenaiAPIKeyPromotion)
                choicePromotionItem(promotions?.settings_header).then(setSettingsHeaderPromotion)
            }, 1000 * 60)
            return () => {
                clearInterval(timer)
            }
        }
        let unlisten: UnlistenFn | undefined
        const appWindow = WebviewWindow.getCurrent()
        appWindow
            .listen('tauri://focus', () => {
                choicePromotionItem(promotions?.openai_api_key).then(setOpenaiAPIKeyPromotion)
                choicePromotionItem(promotions?.settings_header).then(setSettingsHeaderPromotion)
            })
            .then((cb: UnlistenFn) => {
                unlisten = cb
            })
        return () => {
            unlisten?.()
        }
    }, [promotions?.openai_api_key, promotions?.settings_header])

    const { promotionShowed: openaiAPIKeyPromotionShowed } = usePromotionShowed(openaiAPIKeyPromotion)
    const { promotionShowed: settingsHeaderPromotionShowed } = usePromotionShowed(settingsHeaderPromotion)

    const [shouldShowPromotionNotification, setShouldShowPromotionNotification] = useState(false)

    useEffect(() => {
        checkShouldShowPromotionNotification().then(setShouldShowPromotionNotification)
        const ms = 1000 * 60 * 5
        const timer = setInterval(() => {
            checkShouldShowPromotionNotification().then(setShouldShowPromotionNotification)
        }, ms)
        return () => {
            clearInterval(timer)
        }
    }, [showSettings])

    const getFooterBackgroundColor = useCallback(() => {
        if (settings.enableBackgroundBlur) {
            return 'transparent !important'
        }
        return color(theme.colors.backgroundPrimary).alpha(0.5).string()
    }, [settings.enableBackgroundBlur, theme.colors.backgroundPrimary])

    return (
        <div
            className={clsx(styles.popupCard, {
                'yetone-dark': themeType === 'dark',
            })}
            ref={containerRef}
            style={{
                minHeight: vocabularyType !== 'hide' ? '600px' : undefined,
                background: isDesktopApp() ? 'transparent' : theme.colors.backgroundPrimary,
                // On desktop the content container keeps the footer's room itself.
                paddingBottom: showSettings || settings.enableBackgroundBlur || isDesktopApp() ? '0px' : '42px',
                fontSize: settings.uiFontSize,
            }}
        >
            {showSettings && (
                <InnerSettings
                    showSync={props.showSync}
                    onSave={(oldSettings) => {
                        props.onSettingsSave?.(oldSettings)
                    }}
                    headerPromotionID={settingsHeaderPromotion?.id}
                    openaiAPIKeyPromotionID={openaiAPIKeyPromotion?.id}
                />
            )}
            <div
                style={{
                    display: !showSettings ? 'block' : 'none',
                }}
            >
                <div style={props.containerStyle}>
                    <div
                        ref={headerRef}
                        className={styles.popupCardHeaderContainer}
                        data-tauri-drag-region
                        style={{
                            cursor: isDesktopApp() ? 'default' : showLogo ? 'move' : 'default',
                            boxShadow: isDesktopApp() && !isScrolledToTop ? theme.lighting.shadow600 : undefined,
                            background: settings.enableBackgroundBlur ? 'transparent' : '',
                        }}
                    >
                        {showLogo ? (
                            <LogoWithText ref={logoWithTextRef} />
                        ) : (
                            <div style={{ flexShrink: 0, marginInlineEnd: 'auto' }} />
                        )}
                        <div className={styles.popupCardHeaderActionsContainer} ref={languagesSelectorRef}>
                            <div className={styles.from}>
                                <Select
                                    disabled={currentTranslateMode === 'explain-code'}
                                    size='mini'
                                    clearable={false}
                                    options={sourceLangOptions}
                                    value={[{ id: sourceLang }]}
                                    overrides={{
                                        Root: {
                                            style: {
                                                minWidth: '110px',
                                            },
                                        },
                                    }}
                                    onChange={({ value }) => {
                                        const langId = value.length > 0 ? value[0].id : sourceLangOptions[0].id
                                        setSourceLang(langId as LangCode)
                                        setTranslateDeps((v) => {
                                            return {
                                                ...v,
                                                text: editableText,
                                                sourceLang: langId as LangCode,
                                            }
                                        })
                                    }}
                                />
                            </div>
                            <div
                                className={styles.arrow}
                                onClick={() => {
                                    setTranslateDeps((v) => ({
                                        ...v,
                                        text: translatedText,
                                        sourceLang: targetLang ?? 'en',
                                        targetLang: sourceLang,
                                    }))
                                    setSourceLang(targetLang ?? 'en')
                                    setTargetLang(sourceLang)
                                    editorRef.current?.focus()
                                }}
                            >
                                <Tooltip content='Exchange' placement='top'>
                                    <div style={{ display: 'flex' }}>
                                        <TbArrowsExchange />
                                    </div>
                                </Tooltip>
                            </div>
                            <div className={styles.to}>
                                <Select
                                    disabled={currentTranslateMode === 'polishing'}
                                    size='mini'
                                    clearable={false}
                                    options={targetLangOptions}
                                    value={[{ id: targetLang }]}
                                    overrides={{
                                        Root: {
                                            style: {
                                                minWidth: '110px',
                                            },
                                        },
                                    }}
                                    onChange={({ value }) => {
                                        stopAutomaticallyChangeTargetLang.current = true
                                        const langId = value.length > 0 ? value[0].id : targetLangOptions[0].id
                                        setTargetLang(langId as LangCode)
                                        setTranslateDeps((v) => {
                                            return {
                                                ...v,
                                                text: editableText,
                                                targetLang: langId as LangCode,
                                            }
                                        })
                                    }}
                                />
                            </div>
                        </div>
                        <div className={styles.popupCardHeaderButtonGroup} ref={headerActionButtonsRef}>
                            {displayedActions?.map((action) => {
                                return (
                                    <Tooltip
                                        key={action.id}
                                        content={action.mode ? t(action.name) : action.name}
                                        placement={isDesktopApp() ? 'bottom' : 'top'}
                                    >
                                        <Button
                                            size='mini'
                                            kind={action.id === activateAction?.id ? 'primary' : 'secondary'}
                                            className={
                                                action.id === activateAction?.id
                                                    ? '__yetone-activate-action'
                                                    : undefined
                                            }
                                            overrides={{
                                                Root: {
                                                    style: {
                                                        height: '27px',
                                                        display: 'flex',
                                                        flexDirection: 'row',
                                                        alignItems: 'center',
                                                        gap: '4px',
                                                        ...(action.id === activateAction?.id
                                                            ? quietPrimaryButtonStyle
                                                            : undefined),
                                                    },
                                                },
                                            }}
                                            onClick={() => {
                                                setActivateAction(action)
                                                if (action.mode === 'polishing') {
                                                    setTargetLang(sourceLang)
                                                }
                                            }}
                                        >
                                            {action.icon &&
                                                React.createElement(mdIcons[action.icon as keyof typeof mdIcons], {
                                                    size: 15,
                                                })}
                                            {action.id === activateAction?.id && (
                                                <div
                                                    style={{
                                                        maxWidth: 100,
                                                        whiteSpace: 'nowrap',
                                                        overflow: 'hidden',
                                                        textOverflow: 'ellipsis',
                                                    }}
                                                >
                                                    {action.mode ? t(action.name) : action.name}
                                                </div>
                                            )}
                                        </Button>
                                    </Tooltip>
                                )
                            })}
                        </div>
                        {props.showSettingsIcon && (
                            <div className={styles.popupCardHeaderMoreActionsContainer}>
                                <StatefulPopover
                                    autoFocus={false}
                                    triggerType='hover'
                                    showArrow
                                    placement='bottom'
                                    content={
                                        <StatefulMenu
                                            initialState={{
                                                highlightedIndex: hiddenActions.findIndex(
                                                    (action) => action.id === activateAction?.id
                                                ),
                                            }}
                                            onItemSelect={async ({ item }) => {
                                                const actionID = item.id
                                                if (actionID === '__manager__') {
                                                    if (isTauri()) {
                                                        const { commands } = await import('@/tauri/bindings')
                                                        await commands.showActionManagerWindow()
                                                    } else {
                                                        setShowActionManager(true)
                                                    }
                                                    return
                                                }
                                                setActivateAction(actions?.find((a) => a.id === (actionID as number)))
                                            }}
                                            items={[
                                                ...hiddenActions.map((action) => {
                                                    return {
                                                        id: action.id,
                                                        label: (
                                                            <div
                                                                style={{
                                                                    display: 'flex',
                                                                    flexDirection: 'row',
                                                                    alignItems: 'center',
                                                                    gap: 6,
                                                                }}
                                                            >
                                                                {action.icon
                                                                    ? React.createElement(
                                                                          (mdIcons as Record<string, IconType>)[
                                                                              action.icon
                                                                          ],
                                                                          { size: 15 }
                                                                      )
                                                                    : undefined}
                                                                {action.mode ? t(action.name) : action.name}
                                                            </div>
                                                        ),
                                                    }
                                                }),
                                                { divider: true },
                                                {
                                                    id: '__manager__',
                                                    label: (
                                                        <div
                                                            style={{
                                                                display: 'flex',
                                                                flexDirection: 'row',
                                                                alignItems: 'center',
                                                                gap: 6,
                                                                fontWeight: 500,
                                                            }}
                                                        >
                                                            <GiPlatform />
                                                            {t('Action Manager')}
                                                        </div>
                                                    ),
                                                },
                                            ]}
                                        />
                                    }
                                >
                                    <div className={styles.popupCardHeaderMoreActionsBtn}>
                                        <GrMoreVertical />
                                    </div>
                                </StatefulPopover>
                            </div>
                        )}
                    </div>
                    <div
                        className={clsx(
                            styles.popupCardContentContainer,
                            settings.enableBackgroundBlur && styles.popupCardContentContainerBackgroundBlur,
                            isDesktopApp() && styles.desktopContentContainer
                        )}
                        style={
                            isDesktopApp() && headerOuterHeight
                                ? { paddingTop: Math.round(headerOuterHeight) }
                                : undefined
                        }
                    >
                        {settings?.apiURL === defaultAPIURL && (
                            <div>
                                <IpLocationNotification showSettings={showSettings} />
                            </div>
                        )}
                        <div ref={editorContainerRef} className={styles.popupCardEditorContainer}>
                            <div
                                style={{
                                    height: 0,
                                    overflow: 'hidden',
                                }}
                            >
                                {editableText}
                            </div>
                            <Dropzone onDrop={onDrop} noClick={true}>
                                {({ getRootProps, isDragActive }) => (
                                    <div {...getRootProps()}>
                                        {isDragActive ? (
                                            <div className={styles.fileDragArea}> Drop file below </div>
                                        ) : (
                                            <div
                                                className={styles.OCRStatusBar}
                                                style={{
                                                    display: 'flex',
                                                    flexDirection: 'row',
                                                    alignItems: 'center',
                                                    justifyContent: 'center',
                                                    gap: 8,
                                                    opacity: showOCRProcessing ? 1 : 0,
                                                    marginBottom: showOCRProcessing ? 10 : 0,
                                                    fontSize: '11px',
                                                    height: showOCRProcessing ? 26 : 0,
                                                    transition: 'all 0.3s linear',
                                                    overflow: 'hidden',
                                                }}
                                            >
                                                <div
                                                    style={{
                                                        fontSize: '12px',
                                                    }}
                                                >
                                                    {isOCRProcessing ? 'OCR Processing...' : 'OCR Success'}
                                                </div>
                                                {showOCRProcessing && (
                                                    <div>
                                                        <img
                                                            src={
                                                                isOCRProcessing
                                                                    ? getAssetUrl(rocket)
                                                                    : getAssetUrl(partyPopper)
                                                            }
                                                            width='20'
                                                        />{' '}
                                                    </div>
                                                )}
                                            </div>
                                        )}
                                        <div style={{ position: 'relative' }}>
                                            {!!editableText && (
                                                <button
                                                    type='button'
                                                    className={styles.clearInputButton}
                                                    aria-label={t('Clear input')}
                                                    title={t('Clear input')}
                                                    onClick={clearInput}
                                                >
                                                    <RxCross2 size={16} />
                                                </button>
                                            )}
                                            <Textarea
                                                inputRef={editorRef}
                                                autoFocus={autoFocus}
                                                overrides={{
                                                    Root: {
                                                        style: ({ $isFocused }) => {
                                                            // The stock dark theme focuses with a
                                                            // near-white border; keep it visible
                                                            // but quieter.
                                                            const focusBorder =
                                                                $isFocused && themeType === 'dark'
                                                                    ? 'rgba(255, 255, 255, 0.4)'
                                                                    : undefined
                                                            return {
                                                                fontSize: `${settings.fontSize}px !important`,
                                                                width: '100%',
                                                                borderRadius: '8px',
                                                                background: settings.enableBackgroundBlur
                                                                    ? 'transparent !important'
                                                                    : undefined,
                                                                borderWidth: settings.enableBackgroundBlur
                                                                    ? '1px'
                                                                    : undefined,
                                                                borderTopColor: focusBorder,
                                                                borderRightColor: focusBorder,
                                                                borderBottomColor: focusBorder,
                                                                borderLeftColor: focusBorder,
                                                            }
                                                        },
                                                    },
                                                    InputContainer: {
                                                        style: settings.enableBackgroundBlur
                                                            ? ({ $theme, $isFocused }) => ({
                                                                  background:
                                                                      ($isFocused
                                                                          ? $theme.colors.backgroundSecondary
                                                                          : $theme.colors.backgroundTertiary) + '80',
                                                              })
                                                            : null,
                                                    },
                                                    Input: {
                                                        style: {
                                                            fontSize: `${settings.fontSize}px !important`,
                                                            // A fixed 20px line height made the lines of a large
                                                            // font overlap (#1984). !important for the same reason
                                                            // as fontSize: the highlight layer's `font: inherit`.
                                                            lineHeight: 'max(20px, 1.3em) !important',
                                                            padding: '4px 36px 4px 8px',
                                                            color:
                                                                themeType === 'dark'
                                                                    ? theme.colors.contentSecondary
                                                                    : theme.colors.contentPrimary,
                                                            fontFamily:
                                                                currentTranslateMode === 'explain-code'
                                                                    ? 'monospace'
                                                                    : 'inherit',
                                                            textalign: 'start',
                                                        },
                                                    },
                                                }}
                                                value={editableText}
                                                size='mini'
                                                resize='vertical'
                                                rows={
                                                    props.editorRows
                                                        ? props.editorRows
                                                        : Math.min(Math.max(editableText.split('\n').length, 3), 12)
                                                }
                                                onChange={(e) => {
                                                    setEditableText(e.target.value)
                                                    // Emptying the input by hand clears the translation too,
                                                    // the same as the clear button.
                                                    if (!e.target.value) {
                                                        clearTranslation()
                                                    }
                                                }}
                                                onKeyDown={(e) => {
                                                    e.stopPropagation()
                                                    if (e.key !== 'Enter' || e.shiftKey) {
                                                        return
                                                    }
                                                    // Chrome does not fire keypress
                                                    // while an IME is composing, so
                                                    // submitting from keypress made
                                                    // the Enter that commits a
                                                    // candidate disappear; submit
                                                    // from keydown and skip the
                                                    // composing Enter instead.
                                                    if (e.nativeEvent.isComposing || e.nativeEvent.keyCode === 229) {
                                                        return
                                                    }
                                                    handleSubmit(e)
                                                }}
                                                onKeyUp={(e) => {
                                                    e.stopPropagation()
                                                }}
                                                onKeyPress={(e) => {
                                                    e.stopPropagation()
                                                    if (e.key === 'Enter' && !e.shiftKey) {
                                                        // Submitting already
                                                        // happened on keydown; keep
                                                        // the newline out.
                                                        e.preventDefault()
                                                    }
                                                }}
                                            />
                                        </div>
                                        <div
                                            style={{
                                                display: 'flex',
                                                flexDirection: 'row',
                                                alignItems: 'center',
                                                paddingTop: showSubmitButton() ? 8 : 0,
                                                height: showSubmitButton() ? 28 : 0,
                                                transition: 'all 0.3s linear',
                                                overflow: 'hidden',
                                            }}
                                        >
                                            <div className={styles.tokenCount}> {tokenCount} </div>
                                            <div className={styles.flexPlaceHolder} />
                                            <div
                                                style={{
                                                    display: 'flex',
                                                    flexDirection: 'row',
                                                    alignItems: 'center',
                                                    gap: 10,
                                                }}
                                            >
                                                <div className={styles.enterHint}>
                                                    {'Press <Enter> to submit, <Shift+Enter> for a new line.'}
                                                </div>
                                                <Button
                                                    size='mini'
                                                    onClick={handleSubmit}
                                                    startEnhancer={<IoIosRocket size={13} />}
                                                    overrides={{
                                                        StartEnhancer: {
                                                            style: {
                                                                marginInlineEnd: '6px',
                                                            },
                                                        },
                                                        BaseButton: {
                                                            style: {
                                                                fontWeight: 'normal',
                                                                fontSize: '12px',
                                                                padding: '4px 8px',
                                                                ...quietPrimaryButtonStyle,
                                                            },
                                                        },
                                                    }}
                                                >
                                                    {t('Submit')}
                                                </Button>
                                            </div>
                                        </div>
                                    </div>
                                )}
                            </Dropzone>
                            <div className={styles.actionButtonsContainer}>
                                <>
                                    <Tooltip content={t('Upload an image for OCR translation')} placement='bottom'>
                                        <Dropzone onDrop={onDrop}>
                                            {({ getRootProps, getInputProps }) => (
                                                <div {...getRootProps()} className={styles.actionButton}>
                                                    <input {...getInputProps({ multiple: false })} />
                                                    <BsTextareaT size={18} />
                                                </div>
                                            )}
                                        </Dropzone>
                                    </Tooltip>
                                    {enableVocabulary && (
                                        <StatefulTooltip
                                            content={
                                                <Trans
                                                    i18nKey='words are collected'
                                                    values={{
                                                        collectTotal: collectedWordTotal,
                                                    }}
                                                />
                                            }
                                            showArrow
                                            placement='top'
                                        >
                                            <div
                                                className={styles.actionButton}
                                                onClick={() => setShowWordbookButtons((e) => !e)}
                                            >
                                                <AiOutlineFileSync size={18} />
                                            </div>
                                        </StatefulTooltip>
                                    )}
                                    {showWordbookButtons && (
                                        <>
                                            <StatefulTooltip content={t('Collection Review')} showArrow placement='top'>
                                                <div
                                                    className={styles.actionButton}
                                                    onClick={() => setVocabularyType('vocabulary')}
                                                >
                                                    <MdGrade size={18} />
                                                </div>
                                            </StatefulTooltip>
                                            <StatefulTooltip
                                                content={t('Export your collection as a csv file')}
                                                showArrow
                                                placement='top'
                                            >
                                                <div className={styles.actionButton} onClick={onCsvExport}>
                                                    <TbCsv size={18} />
                                                </div>
                                            </StatefulTooltip>
                                            <StatefulTooltip content='Big Bang' showArrow placement='top'>
                                                <div
                                                    className={styles.actionButton}
                                                    onClick={() => setVocabularyType('article')}
                                                >
                                                    <FcIdea size={18} />
                                                </div>
                                            </StatefulTooltip>
                                        </>
                                    )}
                                </>
                                <div style={{ marginInlineStart: 'auto' }}></div>
                                {!!editableText.length && (
                                    <>
                                        {isLoading && (
                                            <Tooltip content={t('Stop')} placement='bottom'>
                                                <div className={styles.actionButton} onClick={handleStopGenerating}>
                                                    <RxStop size={18} />
                                                </div>
                                            </Tooltip>
                                        )}
                                        {!isLoading && translatedText && (
                                            <Tooltip content={t('Retry')} placement='bottom'>
                                                <div onClick={() => forceTranslate()} className={styles.actionButton}>
                                                    <RxReload size={18} />
                                                </div>
                                            </Tooltip>
                                        )}
                                        <Tooltip content={t('Speak')} placement='bottom'>
                                            <div className={styles.actionButton} onClick={clickSpeakerIcon}>
                                                <SpeakerIcon
                                                    size={18}
                                                    divRef={editableTextSpeakingIconRef}
                                                    provider={settings.tts?.provider}
                                                    text={selectedWord ? selectedWord : editableText}
                                                    lang={sourceLang}
                                                    voice={
                                                        settings.tts?.voices?.find((item) => item.lang === sourceLang)
                                                            ?.voice
                                                    }
                                                    rate={settings.tts?.rate}
                                                    volume={settings.tts?.volume}
                                                    onWordBoundary={(wordIndex) => {
                                                        const spokenText = selectedWord || editableText
                                                        const offset = selectedWord
                                                            ? editableText.indexOf(selectedWord)
                                                            : 0
                                                        const word = segmentSpeechText(spokenText, sourceLang).find(
                                                            (part) => part.wordIndex === wordIndex
                                                        )
                                                        if (word && offset >= 0) {
                                                            setSpeakingInputRange([
                                                                offset + word.start,
                                                                offset + word.end,
                                                            ])
                                                        }
                                                    }}
                                                    onPlaybackEnd={() => setSpeakingInputRange(undefined)}
                                                />
                                            </div>
                                        </Tooltip>
                                        <CopyButton text={editableText} styles={styles}></CopyButton>
                                    </>
                                )}
                            </div>
                        </div>
                        {translateDeps.text !== '' && activateAction?.id === translateDeps.action?.id && (
                            <div
                                className={clsx(
                                    styles.popupCardTranslatedContainer,
                                    isDesktopApp() && styles.desktopTranslatedPanel
                                )}
                                ref={translatedContainerRef}
                                dir={translatedLanguageDirection}
                            >
                                {actionStr && (
                                    <div
                                        className={clsx({
                                            [styles.actionStr]: true,
                                            [styles.error]: !!errorMessage,
                                        })}
                                    >
                                        <div>{actionStr}</div>
                                        {isLoading ? (
                                            <span className={styles.writing} key={'1'} />
                                        ) : errorMessage ? (
                                            <span key={'2'}>😢</span>
                                        ) : translateControllerRef.current?.signal.aborted &&
                                          translateControllerRef.current?.signal.reason === 'stop' ? (
                                            <span key={'3'}>⏹️</span>
                                        ) : (
                                            <span key={'4'}>👍</span>
                                        )}
                                    </div>
                                )}
                                {errorMessage ? (
                                    <>
                                        <div className={styles.errorMessage}>
                                            <span>{errorMessage}</span>
                                            <Tooltip content={t('Retry')} placement='bottom'>
                                                <div onClick={() => forceTranslate()} className={styles.actionButton}>
                                                    <RxReload size={18} />
                                                </div>
                                            </Tooltip>
                                        </div>
                                        {settings.provider === 'ChatGPT' && (
                                            <div
                                                style={{
                                                    color: theme.colors.contentPrimary,
                                                }}
                                            >
                                                {t('Go to the')}{' '}
                                                <a
                                                    target='_blank'
                                                    href={
                                                        settings?.i18n?.toLowerCase().includes('zh')
                                                            ? 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/chatgpt-cn.md'
                                                            : 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/chatgpt.md'
                                                    }
                                                    rel='noreferrer'
                                                    style={{
                                                        color: theme.colors.contentSecondary,
                                                    }}
                                                >
                                                    FAQ Page
                                                </a>{' '}
                                                {t('to get the solutions.')}
                                            </div>
                                        )}
                                    </>
                                ) : (
                                    <div
                                        className={clsx(isDesktopApp() && styles.desktopTranslatedBody)}
                                        style={{
                                            width: '100%',
                                        }}
                                    >
                                        <WordHoverProvider enabled={!isLoading} onOpenDetails={handleOpenWordDetails}>
                                            <div
                                                ref={translatedContentRef}
                                                className={clsx(
                                                    styles.popupCardTranslatedContentContainer,
                                                    isDesktopApp() && styles.desktopTranslatedScroll
                                                )}
                                                style={{
                                                    fontSize: settings.fontSize,
                                                }}
                                            >
                                                <div>
                                                    {currentTranslateMode === 'explain-code' ||
                                                    activateAction?.outputRenderingFormat === 'markdown' ? (
                                                        <>
                                                            <Markdown
                                                                // Skip per-word hover/phonetic wrapping while
                                                                // streaming: it multiplies the cost of each
                                                                // incremental re-render and freezes the UI on
                                                                // long outputs. The final render restores it.
                                                                renderText={isLoading ? undefined : renderHoverableText}
                                                                speechLang={
                                                                    isLoading
                                                                        ? undefined
                                                                        : isWordMode
                                                                        ? sourceLang
                                                                        : targetLang ?? 'en'
                                                                }
                                                                speechText={editableText}
                                                                ttsProvider={settings.tts?.provider}
                                                                ttsVoice={
                                                                    settings.tts?.voices?.find(
                                                                        (item) =>
                                                                            item.lang ===
                                                                            (isWordMode
                                                                                ? sourceLang
                                                                                : targetLang ?? 'en')
                                                                    )?.voice
                                                                }
                                                                ttsRate={settings.tts?.rate}
                                                                ttsVolume={settings.tts?.volume}
                                                            >
                                                                {translatedText}
                                                            </Markdown>
                                                            {isLoading && <span className={styles.caret} />}
                                                        </>
                                                    ) : activateAction?.outputRenderingFormat === 'latex' ? (
                                                        <>
                                                            <Latex>{translatedText}</Latex>
                                                            {isLoading && <span className={styles.caret} />}
                                                        </>
                                                    ) : (
                                                        translatedLines.map((line, i) => {
                                                            const lineStart = translatedLines
                                                                .slice(0, i)
                                                                .reduce((length, item) => length + item.length + 1, 0)
                                                            const lineHighlightRange = speakingOutputRange
                                                                ? ([
                                                                      Math.max(0, speakingOutputRange[0] - lineStart),
                                                                      Math.min(
                                                                          line.length,
                                                                          speakingOutputRange[1] - lineStart
                                                                      ),
                                                                  ] as [number, number])
                                                                : undefined
                                                            return (
                                                                <div className={styles.paragraph} key={`p-${i}`}>
                                                                    {isWordMode && i === 0 ? (
                                                                        <div
                                                                            style={{
                                                                                display: 'flex',
                                                                                alignItems: 'center',
                                                                                gap: '5px',
                                                                            }}
                                                                        >
                                                                            {isLoading ? (
                                                                                line
                                                                            ) : (
                                                                                <PhoneticText
                                                                                    text={line}
                                                                                    fallbackText={editableText}
                                                                                    highlightRange={lineHighlightRange}
                                                                                    lang={sourceLang}
                                                                                    provider={settings.tts?.provider}
                                                                                    voice={
                                                                                        settings.tts?.voices?.find(
                                                                                            (item) =>
                                                                                                item.lang === sourceLang
                                                                                        )?.voice
                                                                                    }
                                                                                    rate={settings.tts?.rate}
                                                                                    volume={settings.tts?.volume}
                                                                                    renderText={renderHoverableText}
                                                                                />
                                                                            )}
                                                                            {!isLoading && (
                                                                                <StatefulTooltip
                                                                                    content={
                                                                                        isCollectedWord
                                                                                            ? t(
                                                                                                  'Remove from collection'
                                                                                              )
                                                                                            : t('Add to collection')
                                                                                    }
                                                                                    showArrow
                                                                                    placement='right'
                                                                                >
                                                                                    <div
                                                                                        className={styles.actionButton}
                                                                                        onClick={() =>
                                                                                            onWordCollection(
                                                                                                isCollectedWord
                                                                                            )
                                                                                        }
                                                                                    >
                                                                                        {isCollectedWord ? (
                                                                                            <MdGrade size={18} />
                                                                                        ) : (
                                                                                            <MdOutlineGrade size={18} />
                                                                                        )}
                                                                                    </div>
                                                                                </StatefulTooltip>
                                                                            )}
                                                                        </div>
                                                                    ) : isLoading ? (
                                                                        line
                                                                    ) : (
                                                                        <PhoneticText
                                                                            text={line}
                                                                            fallbackText={editableText}
                                                                            highlightRange={lineHighlightRange}
                                                                            lang={
                                                                                isWordMode
                                                                                    ? sourceLang
                                                                                    : targetLang ?? 'en'
                                                                            }
                                                                            provider={settings.tts?.provider}
                                                                            voice={
                                                                                settings.tts?.voices?.find(
                                                                                    (item) =>
                                                                                        item.lang ===
                                                                                        (isWordMode
                                                                                            ? sourceLang
                                                                                            : targetLang ?? 'en')
                                                                                )?.voice
                                                                            }
                                                                            rate={settings.tts?.rate}
                                                                            volume={settings.tts?.volume}
                                                                            renderText={renderHoverableText}
                                                                        />
                                                                    )}
                                                                    {isLoading && i === translatedLines.length - 1 && (
                                                                        <span className={styles.caret} />
                                                                    )}
                                                                </div>
                                                            )
                                                        })
                                                    )}
                                                </div>
                                            </div>
                                        </WordHoverProvider>
                                        {translatedText && (
                                            <div
                                                ref={actionButtonsRef}
                                                className={clsx(
                                                    styles.actionButtonsContainer,
                                                    isDesktopApp() && styles.desktopActionButtons
                                                )}
                                            >
                                                <div style={{ marginInlineEnd: 'auto' }} />
                                                {!isLoading && (
                                                    <Tooltip content={t('Retry')} placement='bottom'>
                                                        <div
                                                            onClick={() => forceTranslate()}
                                                            className={styles.actionButton}
                                                        >
                                                            <RxReload size={18} />
                                                        </div>
                                                    </Tooltip>
                                                )}
                                                <Tooltip content={t('Speak')} placement='bottom'>
                                                    <div className={styles.actionButton} onClick={clickSpeakerIcon}>
                                                        <SpeakerIcon
                                                            size={18}
                                                            provider={settings.tts?.provider}
                                                            text={translatedText}
                                                            lang={targetLang ?? 'en'}
                                                            voice={
                                                                settings.tts?.voices?.find(
                                                                    (item) => item.lang === targetLang
                                                                )?.voice
                                                            }
                                                            rate={settings.tts?.rate}
                                                            volume={settings.tts?.volume}
                                                            onWordBoundary={(wordIndex) => {
                                                                const word = segmentSpeechText(
                                                                    translatedText,
                                                                    targetLang ?? 'en'
                                                                ).find((part) => part.wordIndex === wordIndex)
                                                                if (word) {
                                                                    setSpeakingOutputRange([word.start, word.end])
                                                                }
                                                            }}
                                                            onPlaybackEnd={() => setSpeakingOutputRange(undefined)}
                                                        />
                                                    </div>
                                                </Tooltip>
                                                {isWordMode && (
                                                    <Tooltip content={t('Auto collect')} placement='bottom'>
                                                        <div
                                                            className={styles.actionButton}
                                                            onClick={() => {
                                                                setIsAutoCollectOn((prevState) => !prevState)
                                                            }}
                                                        >
                                                            {isAutoCollectOn ? (
                                                                <LuStar size={18} />
                                                            ) : (
                                                                <LuStarOff size={18} />
                                                            )}
                                                        </div>
                                                    </Tooltip>
                                                )}
                                                {isTauri() && (
                                                    <Tooltip
                                                        content={`${t('Insert into previous input')} (${
                                                            isMacOS ? '⇧⌘↩' : 'Ctrl+Shift+Enter'
                                                        })`}
                                                        placement='bottom'
                                                    >
                                                        <div
                                                            className={styles.actionButton}
                                                            onClick={handleInsertTranslatedText}
                                                        >
                                                            <RxEnter size={18} />
                                                        </div>
                                                    </Tooltip>
                                                )}
                                                <CopyButton text={translatedText} styles={styles}></CopyButton>
                                            </div>
                                        )}
                                    </div>
                                )}
                                {isNotLogin && settings?.provider === 'ChatGPT' && (
                                    <div
                                        style={{
                                            fontSize: '12px',
                                            color: theme.colors.contentPrimary,
                                        }}
                                    >
                                        <span>{t('Please login to ChatGPT Web')}: </span>
                                        <a
                                            href='https://chat.openai.com'
                                            target='_blank'
                                            rel='noreferrer'
                                            style={{
                                                color: theme.colors.contentSecondary,
                                            }}
                                        >
                                            Login
                                        </a>
                                    </div>
                                )}
                                {isNotLogin && settings?.provider === 'Kimi' && (
                                    <div
                                        style={{
                                            fontSize: '12px',
                                            color: theme.colors.contentPrimary,
                                        }}
                                    >
                                        {isDesktopApp() ? (
                                            <>
                                                {t('Go to the')}{' '}
                                                <a
                                                    target='_blank'
                                                    href={
                                                        settings?.i18n?.toLowerCase().includes('zh')
                                                            ? 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/kimi-cn.md'
                                                            : 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/kimi.md'
                                                    }
                                                    rel='noreferrer'
                                                    style={{
                                                        color: theme.colors.contentSecondary,
                                                    }}
                                                >
                                                    Tutorial
                                                </a>{' '}
                                                {t('to get your API Key.')}
                                            </>
                                        ) : (
                                            <>
                                                <span>{t('Please login to Kimi Web')}: </span>
                                                <a
                                                    href='https://kimi.moonshot.cn/'
                                                    target='_blank'
                                                    rel='noreferrer'
                                                    style={{
                                                        color: theme.colors.contentSecondary,
                                                    }}
                                                >
                                                    Login
                                                </a>
                                            </>
                                        )}
                                    </div>
                                )}
                                {isNotLogin && settings?.provider === 'ChatGLM' && (
                                    <div
                                        style={{
                                            fontSize: '12px',
                                            color: theme.colors.contentPrimary,
                                        }}
                                    >
                                        {isDesktopApp() ? (
                                            <>
                                                {t('Go to the')}{' '}
                                                <a
                                                    target='_blank'
                                                    href={
                                                        settings?.i18n?.toLowerCase().includes('zh')
                                                            ? 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/chatglm-cn.md'
                                                            : 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/chatglm.md'
                                                    }
                                                    rel='noreferrer'
                                                    style={{
                                                        color: theme.colors.contentSecondary,
                                                    }}
                                                >
                                                    Tutorial
                                                </a>{' '}
                                                {t('to get your API Key.')}
                                            </>
                                        ) : (
                                            <>
                                                <span>{t('Please login to ChatGLM Web')}: </span>
                                                <a
                                                    href='https://chatglm.cn/'
                                                    target='_blank'
                                                    rel='noreferrer'
                                                    style={{
                                                        color: theme.colors.contentSecondary,
                                                    }}
                                                >
                                                    Login
                                                </a>
                                            </>
                                        )}
                                    </div>
                                )}
                            </div>
                        )}
                    </div>
                </div>
            </div>
            {props.showSettingsIcon && (
                <div
                    className={styles.footer}
                    style={{
                        boxShadow: isScrolledToBottom ? undefined : theme.lighting.shadow700,
                        backgroundColor: getFooterBackgroundColor(),
                    }}
                >
                    <Tooltip content={showSettings ? t('Go to Translator') : t('Go to Settings')} placement='right'>
                        <Button
                            size='mini'
                            kind='tertiary'
                            overrides={{
                                Root: {
                                    style: footerIconButtonStyle,
                                },
                            }}
                            onClick={async (e) => {
                                e.stopPropagation()
                                e.preventDefault()
                                if (isBrowserExtensionContentScript()) {
                                    const browser = (await import('webextension-polyfill')).default
                                    await browser.runtime.sendMessage({
                                        type: 'openOptionsPage',
                                        openaiAPIKeyPromotionID: openaiAPIKeyPromotion?.id,
                                        headerPromotionID: settingsHeaderPromotion?.id,
                                    })
                                } else {
                                    setShowSettings((s: boolean) => !s)
                                }
                            }}
                        >
                            <div
                                style={{
                                    display: 'flex',
                                    flexDirection: 'row',
                                    alignItems: 'center',
                                    gap: 6,
                                    fontSize: '11px',
                                }}
                            >
                                {showSettings ? (
                                    <TiArrowBack size={15} />
                                ) : (
                                    <div
                                        style={{
                                            position: 'relative',
                                        }}
                                    >
                                        <IoSettingsOutline
                                            style={{
                                                display: 'block',
                                            }}
                                            size={18}
                                        />
                                        {shouldShowPromotionNotification &&
                                            (openaiAPIKeyPromotion || settingsHeaderPromotion) &&
                                            (!openaiAPIKeyPromotionShowed || !settingsHeaderPromotionShowed) && (
                                                <div
                                                    style={{
                                                        position: 'absolute',
                                                        width: '0.45rem',
                                                        height: '0.45rem',
                                                        top: '-4px',
                                                        insetInlineEnd: '-6px',
                                                        borderRadius: '50%',
                                                        backgroundColor: settingsHeaderPromotionShowed
                                                            ? theme.colors.warning400
                                                            : theme.colors.accent300,
                                                    }}
                                                />
                                            )}
                                    </div>
                                )}
                                {showSettings ? t('Go back') : ''}
                            </div>
                        </Button>
                    </Tooltip>
                    {!showSettings && (navCan.back || navCan.forward) && (
                        <div style={{ display: 'flex', alignItems: 'center', gap: '2px' }}>
                            <Tooltip content={t('Back')} placement='top'>
                                <div
                                    onClick={goBack}
                                    className={navCan.back ? styles.actionButton : styles.actionButtonDisabled}
                                >
                                    <IoChevronBackOutline size={18} />
                                </div>
                            </Tooltip>
                            <Tooltip content={t('Forward')} placement='top'>
                                <div
                                    onClick={goForward}
                                    className={navCan.forward ? styles.actionButton : styles.actionButtonDisabled}
                                >
                                    <IoChevronForwardOutline size={18} />
                                </div>
                            </Tooltip>
                        </div>
                    )}
                    {!showSettings && (
                        <div className={styles.poweredBy}>
                            Powered by{' '}
                            <div className={styles.brand}>
                                {React.createElement(engineIcons[activateAction?.provider || settings.provider], {
                                    size: 10,
                                })}
                                {activateAction?.provider || settings.provider}
                            </div>
                            {(activateAction?.apiModel || translateDeps.engineModel) &&
                                ` ${activateAction?.apiModel || translateDeps.engineModel}`}
                            {shouldShowThinkingBadge(activateAction, settings) && ' · Thinking Mode'}
                        </div>
                    )}
                    {!showSettings && (
                        <div className={styles.footerActions}>
                            {availableUpdate && (
                                <Tooltip
                                    content={`${t('A new version is available!')} v${availableUpdate.version}`}
                                    placement='top'
                                >
                                    <button
                                        type='button'
                                        className={styles.updateButton}
                                        aria-label={`${t('Update')} v${availableUpdate.version}`}
                                        onClick={async (event) => {
                                            event.stopPropagation()
                                            event.preventDefault()
                                            const { commands } = await import('@/tauri/bindings')
                                            await commands.showUpdaterWindow()
                                        }}
                                    >
                                        <MdBrowserUpdated size={12} />
                                        <span>{t('Update')}</span>
                                        <span className={styles.updateVersion}>v{availableUpdate.version}</span>
                                    </button>
                                </Tooltip>
                            )}
                            <Tooltip content={t('History')} placement='top'>
                                <Button
                                    size='mini'
                                    kind='tertiary'
                                    overrides={{
                                        Root: {
                                            style: footerIconButtonStyle,
                                        },
                                    }}
                                    onClick={async (event) => {
                                        event.stopPropagation()
                                        event.preventDefault()
                                        if (isTauri()) {
                                            const { commands } = await import('@/tauri/bindings')
                                            await commands.showHistoryWindow()
                                            return
                                        }
                                        setIsHistoryOpen(true)
                                    }}
                                >
                                    <div
                                        style={{
                                            display: 'flex',
                                            flexDirection: 'row',
                                            alignItems: 'center',
                                            gap: 6,
                                        }}
                                    >
                                        <MdHistory size={18} />
                                    </div>
                                </Button>
                            </Tooltip>
                        </div>
                    )}
                </div>
            )}
            {enableVocabulary && (
                <Modal
                    isOpen={vocabularyType !== 'hide'}
                    onClose={() => setVocabularyType('hide')}
                    closeable
                    overrides={{
                        Close: {
                            style: {
                                display: 'none',
                            },
                        },
                    }}
                    size='auto'
                    autoFocus
                    animate
                    role='dialog'
                >
                    <Vocabulary
                        onCancel={() => setVocabularyType('hide')}
                        onInsert={(content, highlightWords) => {
                            setEditableText(content)
                            setHighlightWords(highlightWords)
                            setSelectedWord('')
                            setActivateAction(actions?.find((action) => action.mode === 'translate'))
                            setVocabularyType('hide')
                        }}
                        type={vocabularyType as 'vocabulary' | 'article'}
                    />
                </Modal>
            )}
            <Modal
                isOpen={!isDesktopApp() && showActionManager}
                onClose={() => {
                    setShowActionManager(false)
                    refreshActions()
                }}
                closeable
                size='auto'
                autoFocus
                animate
                role='dialog'
            >
                <ModalHeader>
                    <div
                        style={{
                            padding: 5,
                        }}
                    />
                </ModalHeader>
                <ModalBody>
                    <ActionManager draggable={props.showSettingsIcon} />
                </ModalBody>
            </Modal>
            {isHistoryOpen ? (
                <TranslationHistory
                    isOpen
                    actions={actions ?? []}
                    activeActionId={activateAction?.id}
                    onClose={() => setIsHistoryOpen(false)}
                    onRestore={handleHistoryRestore}
                />
            ) : null}
            <Toaster />
        </div>
    )
}
