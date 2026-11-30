import React, { useCallback, useEffect, useMemo, useReducer, useRef, useState } from 'react'
import _ from 'underscore'
import { Tabs, Tab, StyledTabList, StyledTabPanel } from 'baseui-sd/tabs-motion'
import icon from '../assets/images/icon-large.png'
import beams from '../assets/images/beams.jpg'
import wechat from '../assets/images/wechat.png'
import alipay from '../assets/images/alipay.png'
import toast from 'react-hot-toast'
import * as utils from '../utils'
import { Client as Styletron } from 'styletron-engine-atomic'
import { Provider as StyletronProvider } from 'styletron-react'
import { BaseProvider, LightTheme } from 'baseui-sd'
import { Input } from 'baseui-sd/input'
import { createForm } from './Form'
import { Button, ButtonProps } from 'baseui-sd/button'
import { TranslateMode, APIModel } from '../translate'
import { Select, Value, Option, SelectProps, Options } from 'baseui-sd/select'
import { Combobox } from 'baseui-sd/combobox'
import ChevronDown from 'baseui-sd/icon/chevron-down'
import { SpinnerIcon } from './SpinnerIcon'
import { Checkbox } from 'baseui-sd/checkbox'
import { LangCode, supportedLanguages } from '../lang'
import { useRecordHotkeys } from 'react-hotkeys-hook'
import { createUseStyles } from 'react-jss'
import clsx from 'clsx'
import { ISettings, IThemedStyleProps, LanguageDetectionEngine, ProxyProtocol, ThemeType } from '../types'
import { useTheme } from '../hooks/useTheme'
import { IoCloseCircle, IoRefreshSharp, IoSettingsOutline } from 'react-icons/io5'
import { useTranslation } from 'react-i18next'
import AppConfig from '../../../package.json'
import { useSettings } from '../hooks/useSettings'
import { defaultTTSProvider, langCode2TTSLang, ttsLangTestTextMap } from '../tts'
import { RiDeleteBin5Line } from 'react-icons/ri'
import { IoIosHelpCircleOutline, IoIosSave, IoMdAdd } from 'react-icons/io'
import { TTSProvider } from '../tts/types'
import { fetchEdgeVoices } from '../tts/edge-tts'
import { fetchLocalVoices } from '../tts/local-tts'
import { useThemeType } from '../hooks/useThemeType'
import { Slider } from 'baseui-sd/slider'
import { useLiveQuery } from 'dexie-react-hooks'
import { actionService } from '../services/action'
import { Action } from '../internal-services/db'
import { GlobalSuspense } from './GlobalSuspense'
import { Modal, ModalBody, ModalButton, ModalFooter, ModalHeader } from 'baseui-sd/modal'
import { Provider, engineIcons, getEngine } from '../engines'
import { IModel } from '../engines/interfaces'
import { PiTextbox } from 'react-icons/pi'
import { BsKeyboard } from 'react-icons/bs'
import { TbCloudNetwork } from 'react-icons/tb'
import { Cell, Grid } from 'baseui-sd/layout-grid'
import {
    II18nPromotionContent,
    IPromotionResponse,
    fetchPromotions,
    II18nPromotionContentItem,
    choicePromotionItem,
    IPromotionItem,
} from '../services/promotion'
import useSWR from 'swr'
import { Markdown } from './Markdown'
import type { UnlistenFn } from '@tauri-apps/api/event'
import { usePromotionShowed } from '../hooks/usePromotionShowed'
import { Skeleton } from 'baseui-sd/skeleton'
import { SpeakerIcon } from './SpeakerIcon'
import Toaster from './Toaster'
import { RxSpeakerLoud } from 'react-icons/rx'
import { Notification } from 'baseui-sd/notification'
import { usePromotionNeverDisplay } from '../hooks/usePromotionNeverDisplay'
import { Textarea } from 'baseui-sd/textarea'
import { ProxyTester } from './ProxyTester'
import { CUSTOM_MODEL_ID } from '../constants'
import { filterModelOptions } from './model-option-filter'
import { isMacOS } from '../utils'
import NumberInput from './NumberInput'
import { WebDAVSettings } from './WebDAVSettings'
import { settingKeys } from '../settings-schema'
import { SyncError, type SettingsChanges } from '../webdav-sync'
import { applyWebDAVChanges, getWebDAVState, withWebDAVLock } from '../webdav-schedule'
import { DurationPicker } from './DurationPicker'
import {
    getRecommendedOpenAIAPIPath,
    OPENAI_CHAT_COMPLETIONS_API_PATH,
    OPENAI_PREFERRED_DEFAULT_MODEL,
    OPENAI_RESPONSES_API_PATH,
} from '../openai-api-path'

const langOptions: Value = supportedLanguages.reduce((acc, [id, label]) => {
    return [
        ...acc,
        {
            id,
            label,
        } as Option,
    ]
}, [] as Value)

interface ILanguageSelectorProps {
    value?: string
    onChange?: (value: string) => void
    onBlur?: () => void
}

const linkStyle = {
    color: 'inherit',
    opacity: 0.8,
    cursor: 'pointer',
    outline: 'none',
}

function LanguageSelector({ value, onChange, onBlur }: ILanguageSelectorProps) {
    return (
        <Select
            onBlur={onBlur}
            size='compact'
            clearable={false}
            options={langOptions}
            value={value ? [{ id: value }] : []}
            onChange={({ value }) => {
                const selected = value[0]
                onChange?.(selected?.id as string)
            }}
        />
    )
}

interface ITranslateModeSelectorProps {
    value?: TranslateMode | 'nop'
    onChange?: (value: TranslateMode | 'nop') => void
    onBlur?: () => void
}

function TranslateModeSelector({ value, onChange, onBlur }: ITranslateModeSelectorProps) {
    const actions = useLiveQuery(() => actionService.list())
    const { t } = useTranslation()

    return (
        <Select
            size='compact'
            onBlur={onBlur}
            searchable={false}
            clearable={false}
            value={
                value && [
                    {
                        id: value,
                    },
                ]
            }
            onChange={(params) => {
                onChange?.(params.value[0].id as TranslateMode | 'nop')
            }}
            options={
                [
                    { label: t('Nop'), id: 'nop' },
                    ...(actions?.map((item) => ({
                        label: item.mode ? t(item.name) : item.name,
                        id: item.mode ? item.mode : String(item.id),
                    })) ?? []),
                ] as {
                    label: string
                    id: string
                }[]
            }
        />
    )
}

interface IThemeTypeSelectorProps {
    value?: ThemeType
    onChange?: (value: ThemeType) => void
    onBlur?: () => void
}

function ThemeTypeSelector({ value, onChange, onBlur }: IThemeTypeSelectorProps) {
    const { t } = useTranslation()

    return (
        <Select
            size='compact'
            onBlur={onBlur}
            searchable={false}
            clearable={false}
            value={
                value
                    ? [
                          {
                              id: value,
                          },
                      ]
                    : []
            }
            onChange={(params) => {
                onChange?.(params.value[0].id as ThemeType)
            }}
            options={[
                { label: t('Follow the System'), id: 'followTheSystem' },
                { label: t('Dark'), id: 'dark' },
                { label: t('Light'), id: 'light' },
            ]}
        />
    )
}

interface ILanguageDetectionEngineSelectorProps {
    value?: LanguageDetectionEngine
    onChange?: (value: LanguageDetectionEngine) => void
    onBlur?: () => void
}

function LanguageDetectionEngineSelector({ value, onChange, onBlur }: ILanguageDetectionEngineSelectorProps) {
    const { t } = useTranslation()

    return (
        <Select
            size='compact'
            onBlur={onBlur}
            searchable={false}
            clearable={false}
            value={
                value
                    ? [
                          {
                              id: value,
                          },
                      ]
                    : []
            }
            onChange={(params) => {
                onChange?.(params.value[0].id as LanguageDetectionEngine)
            }}
            options={[
                { label: t('Baidu'), id: 'baidu' },
                { label: t('Google'), id: 'google' },
                { label: t('Bing'), id: 'bing' },
                { label: t('Local'), id: 'local' },
            ]}
        />
    )
}

interface IMiniMaxAPIURLSelectorProps {
    value?: string
    onChange?: (value: string) => void
    onBlur?: () => void
}

function MiniMaxAPIURLSelector({ value, onChange, onBlur }: IMiniMaxAPIURLSelectorProps) {
    const { t } = useTranslation()

    return (
        <Select
            size='compact'
            onBlur={onBlur}
            searchable={false}
            clearable={false}
            value={[{ id: value || utils.miniMaxGlobalAPIURL }]}
            onChange={(params) => {
                onChange?.(params.value[0].id as string)
            }}
            options={[
                { label: `${t('Global')} (api.minimax.io)`, id: utils.miniMaxGlobalAPIURL },
                { label: `${t('Mainland China')} (api.minimaxi.com)`, id: utils.miniMaxChinaAPIURL },
            ]}
        />
    )
}

interface IThinkingLevelSelectorProps {
    value?: string
    onChange?: (value: string) => void
    onBlur?: () => void
}

function ThinkingLevelSelector({ value, onChange, onBlur }: IThinkingLevelSelectorProps) {
    const { t } = useTranslation()

    return (
        <Select
            size='compact'
            onBlur={onBlur}
            searchable={false}
            clearable={false}
            value={value ? [{ id: value }] : [{ id: 'medium' }]}
            onChange={(params) => {
                onChange?.(params.value[0]?.id as string)
                onBlur?.()
            }}
            options={[
                { id: 'low', label: t('Low') },
                { id: 'medium', label: t('Medium') },
                { id: 'high', label: t('High') },
            ]}
        />
    )
}

const useTTSSettingsStyles = createUseStyles({
    label: (props: IThemedStyleProps) => ({
        color: props.theme.colors.contentPrimary,
        fontWeight: 500,
    }),
    voiceSelector: {
        display: 'flex',
        alignItems: 'center',
        gap: '6px',
        width: '100%',
    },
    formControl: {
        display: 'flex',
        flexDirection: 'column',
        gap: '10px',
    },
    tickBar: (props: IThemedStyleProps) => ({
        color: props.theme.colors.contentPrimary,
        display: 'flex',
        justifyContent: 'space-between',
        alignItems: 'center',
        paddingRight: '16px',
        paddingLeft: '16px',
    }),
})

interface ISpeakerButtonProps extends ButtonProps {
    iconSize?: number
    provider?: TTSProvider
    lang: LangCode
    voice: string
    rate?: number
    volume?: number
    text?: string
}

function SpeakerButton({
    iconSize = 13,
    provider,
    text: text_,
    lang,
    voice,
    rate,
    volume,
    ...buttonProps
}: ISpeakerButtonProps) {
    const text = text_ ?? ttsLangTestTextMap[lang]

    return (
        <Button
            shape='circle'
            size='mini'
            {...buttonProps}
            onClick={(e) => {
                e.preventDefault()
                e.stopPropagation()
                const target = e.target as HTMLButtonElement
                target.querySelector('div')?.click()
            }}
        >
            <SpeakerIcon
                size={iconSize}
                provider={provider}
                text={text}
                lang={lang}
                voice={voice}
                rate={rate}
                volume={volume}
            />
        </Button>
    )
}

interface ITTSVoicesSettingsProps {
    value?: ISettings['tts']
    onChange?: (value: ISettings['tts']) => void
    onBlur?: () => void
}

const ttsProviderOptions: {
    label: string
    id: TTSProvider
}[] = [
    { label: 'Local TTS (MeloTTS / Kokoro)', id: 'LocalTTS' },
    // Edge TTS is hidden while its public endpoint is unusable; stored
    // 'EdgeTTS' selections are migrated to 'LocalTTS' in getSettings.
    { label: 'System Default', id: 'WebSpeech' },
]

function TTSVoicesSettings({ value, onChange, onBlur }: ITTSVoicesSettingsProps) {
    console.debug('render tts voices settings')

    const { t } = useTranslation()
    const { theme, themeType } = useTheme()

    const styles = useTTSSettingsStyles({ theme, themeType, isDesktopApp: utils.isDesktopApp() })

    const [showLangSelector, setShowLangSelector] = useState(false)

    const [supportedVoices, setSupportedVoices] = useState<SpeechSynthesisVoice[]>([])

    const provider = value?.provider ?? defaultTTSProvider

    const { data: localVoices, isLoading: isLocalVoicesLoading } = useSWR(
        provider === 'LocalTTS' ? 'localTTSVoices' : null,
        fetchLocalVoices
    )

    const { data: edgeVoices, isLoading: isEdgeVoicesLoading } = useSWR(
        provider === 'EdgeTTS' ? 'edgeVoices' : null,
        fetchEdgeVoices
    )

    const { data: webSpeechVoices, isLoading: isWebSpeechVoicesLoading } = useSWR(
        provider === 'WebSpeech' ? 'webSpeechVoices' : null,
        async () => {
            return speechSynthesis.getVoices()
        }
    )

    const isVoicesLoading = isLocalVoicesLoading || isEdgeVoicesLoading || isWebSpeechVoicesLoading

    useEffect(() => {
        switch (provider) {
            case 'LocalTTS':
                setSupportedVoices(localVoices ?? [])
                break
            case 'EdgeTTS':
                setSupportedVoices(edgeVoices ?? [])
                break
            case 'WebSpeech':
                setSupportedVoices(webSpeechVoices ?? [])
                break
            default:
                setSupportedVoices(edgeVoices ?? [])
                break
        }
    }, [edgeVoices, localVoices, provider, webSpeechVoices])

    const getLangOptions = useCallback(
        (lang: string) => {
            return supportedLanguages.reduce((acc, [langCode, label]) => {
                const ttsLang = langCode2TTSLang[langCode]
                if (ttsLang && supportedVoices.find((v) => v.lang === ttsLang)) {
                    if (value?.voices?.find((item) => item.lang === langCode) && langCode !== lang) {
                        return acc
                    }
                    return [
                        ...acc,
                        {
                            id: langCode,
                            label,
                        } as Option,
                    ]
                }
                return acc
            }, [] as Value)
        },
        [value?.voices, supportedVoices]
    )

    const getVoiceOptions = useCallback(
        (lang: LangCode) => {
            const ttsLang = langCode2TTSLang[lang]
            return supportedVoices
                .filter((v) => v.lang.split('-')[0] === lang || v.lang === ttsLang)
                .filter((v, idx, items) => items.findIndex((item) => item.name === v.name) === idx)
                .map((sv) => ({
                    id: sv.voiceURI,
                    label: (
                        <div
                            style={{
                                display: 'flex',
                                flexDirection: 'row',
                                alignItems: 'center',
                                gap: 8,
                            }}
                            key={sv.voiceURI}
                        >
                            <SpeakerButton
                                shape='round'
                                kind='secondary'
                                iconSize={12}
                                overrides={{
                                    Root: {
                                        style: {
                                            padding: '4px',
                                        },
                                    },
                                }}
                                provider={value?.provider}
                                lang={lang}
                                voice={sv.voiceURI}
                                volume={value?.volume}
                                rate={value?.rate}
                            />
                            {sv.name}
                        </div>
                    ),
                    lang: sv.lang,
                }))
        },
        [supportedVoices, value?.provider, value?.rate, value?.volume]
    )

    const handleDeleteLang = useCallback(
        (lang: string) => {
            const voices = value?.voices ?? []
            const newVoices = voices.filter((item) => {
                return item.lang !== lang
            })
            onChange?.({ ...value, voices: newVoices })
        },
        // eslint-disable-next-line react-hooks/exhaustive-deps
        [value]
    )

    const handleChangeLang = useCallback(
        (prevLang: LangCode, newLang: LangCode) => {
            const voices = value?.voices ?? []
            const newVoices = voices.map((item) => {
                if (item.lang === prevLang) {
                    return {
                        lang: newLang,
                        voice: '',
                    }
                }
                return item
            })
            onChange?.({ ...value, voices: newVoices })
        },
        // eslint-disable-next-line react-hooks/exhaustive-deps
        [value]
    )

    const handleAddLang = useCallback(
        (lang: LangCode) => {
            const voices = value?.voices ?? []
            onChange?.({
                ...value,
                voices: [
                    ...voices,
                    {
                        lang,
                        voice: '',
                    },
                ],
            })
            setShowLangSelector(false)
        },
        // eslint-disable-next-line react-hooks/exhaustive-deps
        [value]
    )

    const handleChangeVoice = useCallback(
        (lang: string, voice: string) => {
            const voices = value?.voices ?? []
            const newVoices = voices.map((item) => {
                if (item.lang === lang) {
                    return {
                        ...item,
                        voice,
                    }
                }
                return item
            })
            onChange?.({ ...value, voices: newVoices })
        },
        // eslint-disable-next-line react-hooks/exhaustive-deps
        [value]
    )

    const handleChangeProvider = useCallback(
        (provider: TTSProvider) => {
            onChange?.({ ...value, provider })
        },
        // eslint-disable-next-line react-hooks/exhaustive-deps
        [value]
    )

    return (
        <div
            style={{
                display: 'flex',
                flexDirection: 'column',
                gap: 20,
                marginTop: 20,
            }}
        >
            <div className={styles.formControl}>
                <label className={styles.label}>{t('Provider')}</label>
                <Select
                    size='compact'
                    clearable={false}
                    searchable={false}
                    options={ttsProviderOptions}
                    value={[{ id: value?.provider ?? defaultTTSProvider }]}
                    onChange={({ option }) => handleChangeProvider(option?.id as TTSProvider)}
                    onBlur={onBlur}
                />
            </div>
            <div className={styles.formControl}>
                <label className={styles.label}>{t('Rate')}</label>
                <Slider
                    min={1}
                    max={20}
                    step={1}
                    value={[value?.rate ?? 10]}
                    onChange={(params) => onChange?.({ ...value, rate: params.value[0] })}
                    overrides={{
                        ThumbValue: () => null,
                        InnerThumb: () => null,
                        TickBar: () => (
                            <div className={styles.tickBar}>
                                <div>{t('Slow')}</div>
                                <div>{t('Fast')}</div>
                            </div>
                        ),
                    }}
                />
            </div>
            <div className={styles.formControl}>
                <label className={styles.label}>{t('Volume')}</label>
                <Slider
                    min={0}
                    max={100}
                    step={1}
                    value={[value?.volume ?? 100]}
                    onChange={(params) => onChange?.({ ...value, volume: params.value[0] })}
                    overrides={{
                        ThumbValue: () => null,
                        InnerThumb: () => null,
                        TickBar: () => (
                            <div className={styles.tickBar}>
                                <div>{t('Quiet')}</div>
                                <div>{t('Loud')}</div>
                            </div>
                        ),
                    }}
                />
            </div>
            <div className={styles.formControl}>
                <label className={styles.label}>{t('Voice')}</label>
                <div
                    style={{
                        display: 'flex',
                        flexDirection: 'column',
                        gap: 10,
                    }}
                >
                    {isVoicesLoading && <Skeleton rows={6} height='300px' width='100%' animation />}
                    {!isVoicesLoading &&
                        (value?.voices ?? []).map(({ lang, voice }) => {
                            const langOptions = getLangOptions(lang)
                            const selectedLang = langOptions.find((opt) => opt.id === lang)
                            const voiceOptions = getVoiceOptions(lang)
                            const selectedVoice = voiceOptions.find((opt) => opt.id === voice)
                            return (
                                <div className={styles.voiceSelector} key={lang}>
                                    <Select
                                        key={`lang-${lang}`}
                                        size='mini'
                                        clearable={false}
                                        options={langOptions}
                                        placeholder={t('Please select a language')}
                                        overrides={{
                                            Root: {
                                                style: {
                                                    width: '115px',
                                                    flexShrink: 0,
                                                },
                                            },
                                        }}
                                        onChange={({ option }) => handleChangeLang(lang, option?.id as LangCode)}
                                        value={selectedLang ? [{ id: selectedLang.id }] : undefined}
                                    />
                                    <Select
                                        size='mini'
                                        options={voiceOptions}
                                        placeholder={t('Please select a voice')}
                                        overrides={{
                                            Root: {
                                                style: {
                                                    flexShrink: 1,
                                                    minWidth: '215px',
                                                },
                                            },
                                        }}
                                        value={selectedVoice ? [{ id: selectedVoice.id }] : undefined}
                                        onChange={({ option }) => handleChangeVoice(lang, option?.id as string)}
                                        clearable={false}
                                        onBlur={onBlur}
                                        autoFocus={!selectedVoice}
                                    />
                                    <Button
                                        shape='circle'
                                        size='mini'
                                        overrides={{
                                            Root: {
                                                style: {
                                                    flexShrink: 0,
                                                },
                                            },
                                        }}
                                        onClick={(e) => {
                                            e.preventDefault()
                                            e.stopPropagation()
                                            handleDeleteLang(lang)
                                        }}
                                    >
                                        <RiDeleteBin5Line size={12} />
                                    </Button>
                                </div>
                            )
                        })}
                </div>
                <div
                    style={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: 10,
                        marginTop: 10,
                    }}
                >
                    {showLangSelector && (
                        <Select
                            size='mini'
                            placeholder={t('Please select a language')}
                            clearable={false}
                            options={getLangOptions('')}
                            onChange={({ option }) => handleAddLang(option?.id as LangCode)}
                            autoFocus
                        />
                    )}
                    <Button
                        size='mini'
                        overrides={{
                            Root: {
                                style: {
                                    flexShrink: 0,
                                },
                            },
                        }}
                        startEnhancer={() => <IoMdAdd size={12} />}
                        onClick={(e) => {
                            e.preventDefault()
                            e.stopPropagation()
                            setShowLangSelector(true)
                        }}
                    >
                        {t('Add')}
                    </Button>
                </div>
            </div>
        </div>
    )
}

interface IProxyProtocolProps {
    value?: ProxyProtocol
    onChange?: (value: ProxyProtocol) => void
    onBlur?: () => void
}

function ProxyProtocolSelector({ value, onChange, onBlur }: IProxyProtocolProps) {
    const options = [
        { label: 'HTTP', id: 'HTTP' },
        { label: 'HTTPS', id: 'HTTPS' },
    ]

    return (
        <Select
            size='compact'
            onBlur={onBlur}
            searchable={false}
            clearable={false}
            value={
                value
                    ? [
                          {
                              id: value,
                              label: options.find((option) => option.id === value)?.label || 'HTTP',
                          },
                      ]
                    : undefined
            }
            onChange={(params) => {
                onChange?.(params.value[0].id as ProxyProtocol)
            }}
            options={options}
        />
    )
}

interface Ii18nSelectorProps {
    value?: string
    onChange?: (value: string) => void
    onBlur?: () => void
}

function Ii18nSelector({ value, onChange, onBlur }: Ii18nSelectorProps) {
    const { i18n } = useTranslation()

    const options = [
        { label: 'English', id: 'en' },
        { label: '简体中文', id: 'zh-Hans' },
        { label: '繁體中文', id: 'zh-Hant' },
        { label: '日本語', id: 'ja' },
        { label: '한국어', id: 'ko' },
        { label: 'ไทย', id: 'th' },
        { label: 'Türkçe', id: 'tr' },
        { label: 'Português (Brasil)', id: 'pt-BR' },
    ]

    return (
        <Select
            size='compact'
            onBlur={onBlur}
            searchable={false}
            clearable={false}
            value={
                value
                    ? [
                          {
                              id: value,
                              label: options.find((option) => option.id === value)?.label || 'en',
                          },
                      ]
                    : undefined
            }
            onChange={(params) => {
                onChange?.(params.value[0].id as string)
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                ;(i18n as any).changeLanguage(params.value[0].id as string)
            }}
            options={options}
        />
    )
}

interface APIModelSelectorProps {
    currentProvider: Provider
    provider: Provider
    apiKey?: string
    value?: string
    onChange?: (value: string) => void
    onBlur?: () => void
}

interface APIModelOption {
    id: string
    label: string
    name: string
    description?: string
}

export function APIModelSelector({
    currentProvider,
    provider,
    apiKey,
    value,
    onChange,
    onBlur,
}: APIModelSelectorProps) {
    const { t } = useTranslation()
    const [isLoading, setIsLoading] = useState(false)
    const [options, setOptions] = useState<APIModelOption[]>([])
    const [errMsg, setErrMsg] = useState<string>()
    const [isChatGPTNotLogin, setIsChatGPTNotLogin] = useState(false)
    const [refreshFlag, refresh] = useReducer((x: number) => x + 1, 0)
    const { theme } = useTheme()

    useEffect(() => {
        setIsChatGPTNotLogin(false)
        setErrMsg('')
        setOptions([])
        if (provider !== currentProvider) {
            return
        }
        const engine = getEngine(provider)
        setIsLoading(true)
        ;(async () => {
            try {
                const models = await engine.listModels(apiKey)
                setOptions(
                    models.map((model: IModel) => ({
                        id: model.id,
                        // label lets the creatable machinery detect an exact
                        // match and skip the redundant "Custom" entry
                        label: model.id,
                        name: model.name,
                        description: model.description,
                    }))
                )
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
            } catch (e: any) {
                if (
                    provider === 'ChatGPT' &&
                    e.message &&
                    (e.message.includes('not login') || e.message.includes('Forbidden'))
                ) {
                    setIsChatGPTNotLogin(true)
                }
                setErrMsg(e.message)
            } finally {
                setIsLoading(false)
            }
        })()
    }, [apiKey, currentProvider, provider, refreshFlag, t, theme.colors.contentPrimary, theme.colors.contentTertiary])

    // Once the user has touched the input, never auto-fill again: filling
    // the default back in the moment the field is cleared makes it
    // impossible to delete the last character while editing.
    const userEditedRef = useRef(false)
    useEffect(() => {
        userEditedRef.current = false
    }, [currentProvider, provider])

    // Filtering has to be driven by what the user typed, never by the committed
    // value. Deriving it from the value makes the option list change as a
    // *result* of picking an option, while baseui still holds the index into
    // the list that was on screen when the click happened - it then resolves
    // that stale index against the new list and both shows and commits a
    // different model than the one clicked.
    const [query, setQuery] = useState('')
    useEffect(() => {
        setQuery('')
    }, [currentProvider, provider])

    useEffect(() => {
        if (provider !== currentProvider || options.length === 0) {
            return
        }
        // Only fill in a default when nothing was ever set: the combobox
        // accepts free-typed model names, so an empty or unlisted value
        // during editing is legitimate and must not be overridden.
        if (value || userEditedRef.current) {
            return
        }
        const optionIDs = options.map((option) => option.id)
        const fallback =
            provider === 'OpenAI' && optionIDs.includes(OPENAI_PREFERRED_DEFAULT_MODEL)
                ? OPENAI_PREFERRED_DEFAULT_MODEL
                : optionIDs.find((id) => id !== CUSTOM_MODEL_ID) ?? optionIDs[0]
        if (fallback) {
            onChange?.(fallback)
        }
    }, [currentProvider, onChange, options, provider, value])

    return (
        <div>
            <div
                style={{
                    display: 'flex',
                    flexDirection: 'row',
                    alignItems: 'center',
                    gap: 4,
                }}
            >
                <div style={{ flexGrow: 1 }}>
                    <Combobox
                        // Every provider's selector is mounted inside a
                        // display:none block, where baseui's listboxWidth memo
                        // permanently caches '0px' (the ref identity never
                        // changes, so it never re-measures). Remounting on
                        // activation re-measures while the block is visible.
                        key={provider === currentProvider ? 'active' : 'inactive'}
                        size='compact'
                        value={value ?? ''}
                        onChange={(nextValue, option) => {
                            userEditedRef.current = true
                            // baseui passes the option only when one was picked
                            // from the listbox; a null option means the user
                            // typed, which is the only thing that may refilter.
                            if (!option) {
                                setQuery(String(nextValue ?? ''))
                            }
                            onChange?.(nextValue as APIModel)
                        }}
                        onBlur={onBlur}
                        options={filterModelOptions(options, query)}
                        mapOptionToString={(option: APIModelOption) => option.id}
                        mapOptionToNode={({ option }: { isSelected: boolean; option: APIModelOption }) => (
                            <div
                                style={{
                                    display: 'flex',
                                    flexDirection: 'column',
                                    gap: 3,
                                    paddingTop: 4,
                                    paddingBottom: 4,
                                }}
                            >
                                <div
                                    style={{
                                        fontSize: '14px',
                                        color: theme.colors.contentPrimary,
                                    }}
                                >
                                    {option.name}
                                </div>
                                {option.description && (
                                    <div
                                        style={{
                                            fontSize: '12px',
                                            color: theme.colors.contentTertiary,
                                        }}
                                    >
                                        {option.description}
                                    </div>
                                )}
                            </div>
                        )}
                        listBoxLabel={t('API Model')}
                        overrides={{
                            Input: {
                                props: {
                                    // A visible dropdown affordance; its click
                                    // bubbles to the combobox container, which
                                    // opens the listbox.
                                    endEnhancer: <ChevronDown size={20} />,
                                    overrides: {
                                        // Match the Select rows: baseui pads the
                                        // enhancer 10px each side and the input 14px,
                                        // which left a visibly wider gap between the
                                        // chevron and the input edge than the Select
                                        // arrow has.
                                        EndEnhancer: {
                                            style: {
                                                paddingLeft: '0',
                                                paddingRight: '0',
                                            },
                                        },
                                        Root: {
                                            style: {
                                                paddingRight: '12px',
                                            },
                                        },
                                        Input: {
                                            style: {
                                                paddingLeft: '12px',
                                            },
                                        },
                                    },
                                },
                            },
                            ListItem: {
                                style: {
                                    // The default list item height is fixed and
                                    // too small for the two-line model entries,
                                    // making rows overlap.
                                    height: 'auto',
                                    paddingTop: '6px',
                                    paddingBottom: '6px',
                                },
                                props: {
                                    // WebKit reports relatedTarget=null when a
                                    // non-focusable list item is clicked, so the
                                    // combobox mistakes the click for an outside
                                    // blur; the blur-save then races the option
                                    // click and reverts the picked value. Keep
                                    // focus in the input instead.
                                    onMouseDown: (event: React.MouseEvent) => {
                                        event.preventDefault()
                                    },
                                },
                            },
                        }}
                    />
                </div>
                {isLoading && <SpinnerIcon size={14} />}
                <Button
                    size='compact'
                    kind='secondary'
                    onClick={(e) => {
                        e.preventDefault()
                        e.stopPropagation()
                        refresh()
                    }}
                >
                    <IoRefreshSharp size={16} />
                </Button>
            </div>
            <div
                style={{
                    display: 'flex',
                    flexDirection: 'column',
                    gap: 4,
                }}
            >
                {errMsg && (
                    <div
                        style={{
                            color: 'red',
                        }}
                    >
                        {errMsg}
                    </div>
                )}
                {isChatGPTNotLogin && (
                    <div
                        style={{
                            color: theme.colors.contentPrimary,
                        }}
                    >
                        <span>{t('Please login to ChatGPT Web')}: </span>
                        <a href='https://chat.openai.com' target='_blank' rel='noreferrer' style={linkStyle}>
                            Login
                        </a>
                    </div>
                )}
            </div>
        </div>
    )
}

interface AutoTranslateCheckboxProps {
    value?: boolean
    onChange?: (value: boolean) => void
    onBlur?: () => void
}

function AutoTranslateCheckbox({ value, onChange, onBlur }: AutoTranslateCheckboxProps) {
    return (
        <Checkbox
            checkmarkType='toggle_round'
            checked={value}
            onChange={(e) => {
                onChange?.(e.target.checked)
                onBlur?.()
            }}
        />
    )
}

interface MyCheckboxProps {
    value?: boolean
    onChange?: (value: boolean) => void
    onBlur?: () => void
}

function MyCheckbox({ value, onChange, onBlur }: MyCheckboxProps) {
    return (
        <Checkbox
            checkmarkType='toggle_round'
            checked={value}
            onChange={(e) => {
                onChange?.(e.target.checked)
                onBlur?.()
            }}
        />
    )
}

interface RestorePreviousPositionCheckboxProps {
    value?: boolean
    onChange?: (value: boolean) => void
    onBlur?: () => void
}

function RestorePreviousPositionCheckbox({ value, onChange, onBlur }: RestorePreviousPositionCheckboxProps) {
    return (
        <Checkbox
            checkmarkType='toggle_round'
            checked={value}
            onChange={(e) => {
                onChange?.(e.target.checked)
                onBlur?.()
            }}
        />
    )
}
interface SelectInputElementsProps {
    value?: boolean
    onChange?: (value: boolean) => void
    onBlur?: () => void
}

function SelectInputElementsCheckbox({ value, onChange, onBlur }: SelectInputElementsProps) {
    return (
        <Checkbox
            checkmarkType='toggle_round'
            checked={value}
            onChange={(e) => {
                onChange?.(e.target.checked)
                onBlur?.()
            }}
        />
    )
}

interface ReadSelectedWordsFromInputElementsProps {
    value?: boolean
    onChange?: (value: boolean) => void
    onBlur?: () => void
}

function ReadSelectedWordsFromInputElementsCheckbox({
    value,
    onChange,
    onBlur,
}: ReadSelectedWordsFromInputElementsProps) {
    return (
        <Checkbox
            checkmarkType='toggle_round'
            checked={value}
            onChange={(e) => {
                onChange?.(e.target.checked)
                onBlur?.()
            }}
        />
    )
}

interface RunAtStartupCheckboxProps {
    value?: boolean
    onChange?: (value: boolean) => void
    onBlur?: () => void
}

function RunAtStartupCheckbox({ value, onChange, onBlur }: RunAtStartupCheckboxProps) {
    return (
        <Checkbox
            checkmarkType='toggle_round'
            checked={value}
            onChange={(e) => {
                onChange?.(e.target.checked)
                onBlur?.()
            }}
        />
    )
}

interface UseCompactLookupCheckboxProps {
    value?: boolean
    onChange?: (value: boolean) => void
    onBlur?: () => void
}

function UseCompactLookupCheckbox({ value, onChange, onBlur }: UseCompactLookupCheckboxProps) {
    return (
        <Checkbox
            checkmarkType='toggle_round'
            checked={value}
            onChange={(e) => {
                onChange?.(e.target.checked)
                onBlur?.()
            }}
        />
    )
}

const useStyles = createUseStyles({
    headerPromotion: (props: IThemedStyleProps) => {
        return {
            '& p': {
                margin: '1px 0',
            },
            '& a': {
                color: props.theme.colors.contentPrimary,
                textDecoration: 'underline',
            },
        }
    },
    promotion: (props: IThemedStyleProps) => {
        return {
            'display': 'flex',
            'flexDirection': 'column',
            'gap': '4px',
            'borderRadius': '12px',
            'padding': '10px 14px',
            'color': props.themeType === 'dark' ? props.theme.colors.black : props.theme.colors.contentPrimary,
            'backgroundColor': props.theme.colors.warning100,
            '& p': {
                margin: '2px 0',
            },
            '& a': {
                color: props.themeType === 'dark' ? props.theme.colors.black : props.theme.colors.contentPrimary,
                textDecoration: 'underline',
            },
        }
    },
    disclaimer: (props: IThemedStyleProps) => {
        return {
            'color': props.theme.colors.contentPrimary,
            'lineHeight': 1.8,
            '& a': {
                color: props.theme.colors.contentPrimary,
                textDecoration: 'underline',
            },
        }
    },
    footer: (props: IThemedStyleProps) =>
        props.isDesktopApp
            ? {
                  zIndex: 999,
                  color: props.theme.colors.contentSecondary,
                  position: 'fixed',
                  width: '100%',
                  height: '42px',
                  cursor: 'pointer',
                  left: '0',
                  bottom: '0',
                  paddingLeft: '14px',
                  display: 'flex',
                  alignItems: 'center',
                  background: props.themeType === 'dark' ? 'rgba(31, 31, 31, 0.65)' : 'rgba(255, 255, 255, 0.65)',
                  backdropFilter: 'blur(20px)',
                  WebkitBackdropFilter: 'blur(20px)',
                  borderTop: `1px solid ${props.themeType === 'dark' ? 'rgba(255,255,255,0.06)' : 'rgba(0,0,0,0.06)'}`,
                  transition: 'background 0.3s ease',
              }
            : {
                  color: props.theme.colors.contentSecondary,
                  position: 'absolute',
                  cursor: 'pointer',
                  bottom: '16px',
                  left: '6px',
                  lineHeight: '1',
              },
})

const useHotkeyRecorderStyles = createUseStyles({
    'hotkeyRecorder': (props: IThemedStyleProps) => ({
        position: 'relative',
        height: '34px',
        lineHeight: '34px',
        padding: '0 14px',
        borderRadius: '10px',
        width: '300px',
        cursor: 'pointer',
        border: '1px dashed transparent',
        backgroundColor: props.themeType === 'dark' ? 'rgba(255,255,255,0.06)' : 'rgba(0,0,0,0.04)',
        color: props.theme.colors.primary,
        transition: 'all 0.2s ease',
    }),
    'clearHotkey': {
        position: 'absolute',
        top: '10px',
        right: '12px',
    },
    'caption': (props: IThemedStyleProps) => ({
        marginTop: '4px',
        fontSize: '11px',
        color: props.theme.colors.contentTertiary,
    }),
    'recording': {
        animation: '$recording 2s infinite',
    },
    '@keyframes recording': {
        '0%': {
            backgroundColor: 'transparent',
        },
        '50%': {
            backgroundColor: 'rgba(128,128,128,0.12)',
            borderColor: 'rgba(128,128,128,0.4)',
        },
        '100%': {
            backgroundColor: 'transparent',
        },
    },
})

interface IHotkeyRecorderProps {
    value?: string
    onChange?: (value: string) => void
    onBlur?: () => void
    testId?: string
}

function HotkeyRecorder({ value, onChange, onBlur, testId }: IHotkeyRecorderProps) {
    const { theme, themeType } = useTheme()

    const { t } = useTranslation()

    const styles = useHotkeyRecorderStyles({ themeType, theme })
    const [keys, { start, stop, isRecording }] = useRecordHotkeys()

    const [hotKeys, setHotKeys] = useState<string[]>([])
    useEffect(() => {
        if (value) {
            setHotKeys(
                value
                    .replace(/-/g, '+')
                    .split('+')
                    .map((k) => k.trim())
                    .filter(Boolean)
            )
        }
    }, [value])

    useEffect(() => {
        let keys_ = Array.from(keys)
        if (keys_ && keys_.length > 0) {
            keys_ = keys_.map((k) => (k.toLowerCase() === 'meta' ? 'CommandOrControl' : k))
            setHotKeys(keys_)
            onChange?.(keys_.join('+'))
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [keys])

    useEffect(() => {
        if (!isRecording) {
            onChange?.(hotKeys.join('+'))
        }
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [hotKeys, isRecording])

    useEffect(() => {
        const stopRecording = () => {
            if (isRecording) {
                stop()
                onBlur?.()
            }
        }
        document.addEventListener('click', stopRecording)
        return () => {
            document.removeEventListener('click', stopRecording)
        }
    }, [isRecording, onBlur, stop])

    function clearHotkey() {
        onChange?.('')
        setHotKeys([])
    }

    return (
        <div>
            <div
                onClick={(e) => {
                    e.stopPropagation()
                    e.currentTarget.focus()
                    if (!isRecording) {
                        start()
                    } else {
                        stop()
                    }
                }}
                data-testid={testId}
                className={clsx(styles.hotkeyRecorder, {
                    [styles.recording]: isRecording,
                })}
            >
                {hotKeys.join(' + ')}
                {!isRecording && hotKeys.length > 0 ? (
                    <IoCloseCircle
                        className={styles.clearHotkey}
                        onClick={(e: React.MouseEvent<SVGElement>) => {
                            e.stopPropagation()
                            clearHotkey()
                        }}
                    />
                ) : null}
            </div>
            <div className={styles.caption}>
                {isRecording ? t('Please press the hotkey you want to set.') : t('Click above to set hotkeys.')}
            </div>
        </div>
    )
}

interface IAddProviderIconsProps {
    options: Options
    currentProvider?: Provider
    hasPromotion?: boolean
    theme: typeof LightTheme
}

const addProviderIcons = ({ options, currentProvider, hasPromotion, theme }: IAddProviderIconsProps) => {
    if (!Array.isArray(options)) {
        return options
    }
    return options.map((item) => {
        if (typeof item.label !== 'string') {
            return item
        }
        const icon = engineIcons[item.id as Provider]
        if (!icon) {
            return item
        }
        let label = (
            <div
                style={{
                    display: 'flex',
                    flexDirection: 'row',
                    alignItems: 'center',
                    gap: 8,
                }}
            >
                {React.createElement(icon, { size: 10 }, [])}
                {item.label}
            </div>
        )
        if (item.id === 'OpenAI') {
            label = (
                <div
                    style={{
                        display: 'flex',
                        flexDirection: 'row',
                        alignItems: 'center',
                        gap: 10,
                    }}
                >
                    {label}
                    {hasPromotion && currentProvider !== 'OpenAI' && (
                        <div
                            style={{
                                width: '0.45rem',
                                height: '0.45rem',
                                borderRadius: '50%',
                                backgroundColor: theme.colors.warning300,
                            }}
                        />
                    )}
                </div>
            )
        }
        return {
            ...item,
            label,
        }
    })
}

interface IProviderSelectorProps {
    value?: Provider
    onChange?: (value: Provider) => void
    hasPromotion?: boolean
}

export function ProviderSelector({ value, onChange, hasPromotion }: IProviderSelectorProps) {
    const { theme } = useTheme()
    const { t } = useTranslation()

    let overrides: SelectProps['overrides'] = undefined
    if (hasPromotion && value !== 'OpenAI') {
        overrides = {
            ControlContainer: {
                style: {
                    borderColor: theme.colors.warning300,
                },
            },
        }
    }

    const options = utils.isDesktopApp()
        ? ([
              { label: 'OpenAI', id: 'OpenAI' },
              { label: 'TeamoRouter', id: 'TeamoRouter' },
              { label: 'OpenRouter', id: 'OpenRouter' },
              { label: 'LiteLLM', id: 'LiteLLM' },
              { label: 'Claude', id: 'Claude' },
              { label: `Kimi (${t('Free')})`, id: 'Kimi' },
              { label: `${t('ChatGLM')} (${t('Free')})`, id: 'ChatGLM' },
              { label: 'Cohere', id: 'Cohere' },
              { label: `Ollama (${t('Local Model')})`, id: 'Ollama' },
              { label: 'Gemini', id: 'Gemini' },
              // { label: 'ChatGPT (Web)', id: 'ChatGPT' },
              { label: 'Azure', id: 'Azure' },
              { label: 'MiniMax', id: 'MiniMax' },
              { label: 'Moonshot', id: 'Moonshot' },
              { label: 'Groq', id: 'Groq' },
              { label: 'DeepSeek', id: 'DeepSeek' },
              { label: 'Cerebras', id: 'Cerebras' },
          ] as {
              label: string
              id: Provider
          }[])
        : ([
              { label: 'OpenAI', id: 'OpenAI' },
              { label: 'TeamoRouter', id: 'TeamoRouter' },
              { label: 'OpenRouter', id: 'OpenRouter' },
              { label: 'LiteLLM', id: 'LiteLLM' },
              { label: 'Claude', id: 'Claude' },
              { label: `Kimi (${t('Free')})`, id: 'Kimi' },
              { label: `${t('ChatGLM')} (${t('Free')})`, id: 'ChatGLM' },
              { label: 'ChatGPT (Web)', id: 'ChatGPT' },
              { label: 'Cohere', id: 'Cohere' },
              { label: 'Gemini', id: 'Gemini' },
              { label: 'Azure', id: 'Azure' },
              { label: 'MiniMax', id: 'MiniMax' },
              { label: 'Moonshot', id: 'Moonshot' },
              { label: 'Groq', id: 'Groq' },
              { label: 'DeepSeek', id: 'DeepSeek' },
              { label: 'Cerebras', id: 'Cerebras' },
          ] as {
              label: string
              id: Provider
          }[])

    return (
        <Select
            overrides={overrides}
            size='compact'
            searchable={false}
            clearable={false}
            value={
                value && [
                    {
                        id: value,
                    },
                ]
            }
            onChange={(params) => {
                onChange?.(params.value[0].id as Provider | 'OpenAI')
            }}
            options={addProviderIcons({
                options,
                currentProvider: value,
                hasPromotion,
                theme,
            })}
        />
    )
}

const { Form, FormItem, useForm } = createForm<ISettings>()

interface IInnerSettingsProps {
    showFooter?: boolean
    onSave?: (oldSettings: ISettings) => void
    headerPromotionID?: string
    openaiAPIKeyPromotionID?: string
}

interface ISettingsProps extends IInnerSettingsProps {
    engine: Styletron
}

export function Settings({ engine, ...props }: ISettingsProps) {
    const { theme } = useTheme()
    return (
        <StyletronProvider value={engine}>
            <BaseProvider theme={theme}>
                <GlobalSuspense>
                    <InnerSettings {...props} />
                </GlobalSuspense>
            </BaseProvider>
        </StyletronProvider>
    )
}

interface IPerActionModelConfigProps {
    settings: ISettings
}

// Persist selected action across Settings open/close cycles
let lastSelectedActionId: number | undefined

function PerActionModelConfig({ settings }: IPerActionModelConfigProps) {
    const { t } = useTranslation()
    const { theme } = useTheme()
    const actions = useLiveQuery(() => actionService.list(), [])
    const [selectedActionId, setSelectedActionId] = useState<number | undefined>(lastSelectedActionId)
    const [selectedAction, setSelectedAction] = useState<Action | undefined>(undefined)
    const [useCustomModel, setUseCustomModel] = useState(false)
    const [actionProvider, setActionProvider] = useState<Provider | undefined>(undefined)
    const [actionModel, setActionModel] = useState<string | undefined>(undefined)
    const [isCustomModelName, setIsCustomModelName] = useState(false)
    const [actionThinking, setActionThinking] = useState(false)
    const [actionThinkingLevel, setActionThinkingLevel] = useState<string>('medium')

    // When actions load, default to first action (or restore last selection)
    useEffect(() => {
        if (actions && actions.length > 0 && selectedActionId === undefined) {
            setSelectedActionId(actions[0].id)
        }
    }, [actions, selectedActionId])

    // Persist selected action for next Settings open
    useEffect(() => {
        lastSelectedActionId = selectedActionId
    }, [selectedActionId])

    // When selected action changes, load its settings
    useEffect(() => {
        if (!actions || selectedActionId === undefined) return
        const action = actions.find((a) => a.id === selectedActionId)
        setSelectedAction(action)
        if (action) {
            const hasCustom = !!(action.provider || action.apiModel)
            setUseCustomModel(hasCustom)
            setActionProvider(action.provider || settings.provider)
            setActionModel(action.apiModel || '')
            setIsCustomModelName(false)
            setActionThinking(action.thinking ?? false)
            setActionThinkingLevel(action.thinkingLevel ?? 'medium')
        }
    }, [actions, selectedActionId, settings.provider])

    const handleSave = useCallback(
        async (provider?: Provider, model?: string, enabled?: boolean, thinking?: boolean, thinkingLevel?: string) => {
            if (!selectedAction) return
            const shouldEnable = enabled !== undefined ? enabled : useCustomModel
            if (shouldEnable) {
                await actionService.update(selectedAction, {
                    provider: provider ?? actionProvider,
                    apiModel: model ?? actionModel,
                    thinking: thinking ?? actionThinking,
                    thinkingLevel: (thinkingLevel ?? actionThinkingLevel) as 'low' | 'medium' | 'high',
                })
            } else {
                // Explicitly clear per-action overrides
                await actionService.update(selectedAction, {
                    provider: undefined,
                    apiModel: undefined,
                    thinking: undefined,
                    thinkingLevel: undefined,
                })
            }
        },
        [selectedAction, useCustomModel, actionProvider, actionModel, actionThinking, actionThinkingLevel]
    )

    const actionOptions = useMemo(() => {
        if (!actions) return []
        return actions.map((action) => ({
            id: action.id,
            label: action.mode ? t(action.name) : action.name,
        }))
    }, [actions, t])

    const apiKey = actionProvider ? utils.getAPIKeyForProvider(actionProvider, settings) : undefined

    return (
        <div
            style={{
                border: `1px solid ${theme.colors.borderOpaque}`,
                borderRadius: '8px',
                padding: '16px',
                marginBottom: '16px',
            }}
        >
            <div
                style={{
                    fontSize: '14px',
                    fontWeight: 600,
                    marginBottom: '12px',
                    color: theme.colors.contentPrimary,
                }}
            >
                {t('Per-Action Model')}
            </div>
            <div style={{ marginBottom: '12px' }}>
                <div
                    style={{
                        fontSize: '12px',
                        marginBottom: '4px',
                        color: theme.colors.contentSecondary,
                    }}
                >
                    {t('Select an action to configure its model')}
                </div>
                <Select
                    size='compact'
                    searchable={false}
                    clearable={false}
                    value={selectedActionId !== undefined ? [{ id: selectedActionId }] : []}
                    onChange={(params) => {
                        const id = params.value[0]?.id as number
                        setSelectedActionId(id)
                    }}
                    options={actionOptions}
                />
            </div>
            {selectedAction && (
                <>
                    <div style={{ marginBottom: '12px' }}>
                        <Checkbox
                            checked={useCustomModel}
                            onChange={(e) => {
                                const checked = (e.target as HTMLInputElement).checked
                                setUseCustomModel(checked)
                                handleSave(actionProvider, actionModel, checked)
                            }}
                        >
                            <span style={{ fontSize: '13px' }}>{t('Use custom model for this action')}</span>
                        </Checkbox>
                    </div>
                    {useCustomModel ? (
                        <>
                            <div style={{ marginBottom: '8px' }}>
                                <div
                                    style={{
                                        fontSize: '12px',
                                        marginBottom: '4px',
                                        color: theme.colors.contentSecondary,
                                    }}
                                >
                                    {t('Action Provider')}
                                </div>
                                <ProviderSelector
                                    value={actionProvider}
                                    onChange={(provider) => {
                                        setActionProvider(provider)
                                        setActionModel('')
                                        handleSave(provider, '', true)
                                    }}
                                />
                            </div>
                            <div style={{ marginBottom: '8px' }}>
                                <div
                                    style={{
                                        fontSize: '12px',
                                        marginBottom: '4px',
                                        color: theme.colors.contentSecondary,
                                    }}
                                >
                                    {t('Action Model')}
                                </div>
                                <APIModelSelector
                                    currentProvider={actionProvider || settings.provider}
                                    provider={actionProvider || settings.provider}
                                    apiKey={apiKey}
                                    value={isCustomModelName ? CUSTOM_MODEL_ID : actionModel}
                                    onChange={(model) => {
                                        if (model === CUSTOM_MODEL_ID) {
                                            setIsCustomModelName(true)
                                            setActionModel('')
                                        } else {
                                            setIsCustomModelName(false)
                                            setActionModel(model)
                                            handleSave(actionProvider, model, true)
                                        }
                                    }}
                                />
                            </div>
                            {isCustomModelName && (
                                <div style={{ marginBottom: '8px' }}>
                                    <div
                                        style={{
                                            fontSize: '12px',
                                            marginBottom: '4px',
                                            color: theme.colors.contentSecondary,
                                        }}
                                    >
                                        {t('Custom Model Name')}
                                    </div>
                                    <Input
                                        size='compact'
                                        placeholder='e.g. claude-sonnet-4-20250514'
                                        value={actionModel || ''}
                                        onChange={(e) => {
                                            const val = (e.target as HTMLInputElement).value
                                            setActionModel(val)
                                        }}
                                        onBlur={() => {
                                            handleSave(actionProvider, actionModel, true)
                                        }}
                                    />
                                </div>
                            )}
                            {actionProvider === 'Claude' && (
                                <>
                                    <div style={{ marginBottom: '8px' }}>
                                        <Checkbox
                                            checked={actionThinking}
                                            onChange={(e) => {
                                                const checked = (e.target as HTMLInputElement).checked
                                                setActionThinking(checked)
                                                handleSave(
                                                    actionProvider,
                                                    actionModel,
                                                    true,
                                                    checked,
                                                    actionThinkingLevel
                                                )
                                            }}
                                        >
                                            <span style={{ fontSize: '13px' }}>{t('Enable Extended Thinking')}</span>
                                        </Checkbox>
                                    </div>
                                    {actionThinking && (
                                        <div style={{ marginBottom: '8px' }}>
                                            <div
                                                style={{
                                                    fontSize: '12px',
                                                    marginBottom: '4px',
                                                    color: theme.colors.contentSecondary,
                                                }}
                                            >
                                                {t('Thinking Level')}
                                            </div>
                                            <Select
                                                size='compact'
                                                searchable={false}
                                                clearable={false}
                                                options={[
                                                    { id: 'low', label: t('Low') },
                                                    { id: 'medium', label: t('Medium') },
                                                    { id: 'high', label: t('High') },
                                                ]}
                                                value={[{ id: actionThinkingLevel }]}
                                                onChange={(params) => {
                                                    const level = params.value[0]?.id as string
                                                    setActionThinkingLevel(level)
                                                    handleSave(actionProvider, actionModel, true, actionThinking, level)
                                                }}
                                            />
                                        </div>
                                    )}
                                </>
                            )}
                        </>
                    ) : (
                        <div
                            style={{
                                fontSize: '12px',
                                color: theme.colors.contentTertiary,
                                fontStyle: 'italic',
                            }}
                        >
                            {t('Using global settings')}
                        </div>
                    )}
                </>
            )}
        </div>
    )
}

export function InnerSettings({
    onSave,
    showFooter = false,
    openaiAPIKeyPromotionID,
    headerPromotionID,
}: IInnerSettingsProps) {
    const { data: promotions, mutate: refetchPromotions } = useSWR<IPromotionResponse>('promotions', fetchPromotions)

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

    const isTauri = utils.isTauri()
    const showWebDAV = isTauri || utils.isBrowserExtensionOptions()
    const registerFocusListener = useCallback(
        async (handler: () => void): Promise<UnlistenFn | undefined> => {
            if (!isTauri) {
                return undefined
            }
            try {
                const { WebviewWindow } = await import('@tauri-apps/api/webviewWindow')
                const appWindow = WebviewWindow.getCurrent()
                return await appWindow.listen('tauri://focus', handler)
            } catch (error) {
                console.error('Failed to register Tauri focus listener', error)
                return undefined
            }
        },
        [isTauri]
    )
    const trackTauriEvent = useCallback(
        async (eventName: string, payload?: Record<string, string | number>) => {
            if (!isTauri) {
                return
            }
            try {
                const { trackEvent } = await import('@aptabase/tauri')
                await trackEvent(eventName, payload)
            } catch (error) {
                console.error(`Failed to track event ${eventName}`, error)
            }
        },
        [isTauri]
    )

    useEffect(() => {
        if (!isTauri) {
            return undefined
        }
        let disposed = false
        let unlisten: UnlistenFn | undefined

        registerFocusListener(() => {
            refetchPromotions()
        })
            .then((cb) => {
                if (!cb) {
                    return
                }
                if (disposed) {
                    cb()
                    return
                }
                unlisten = cb
            })
            .catch((error) => {
                console.error('Failed to set promotions focus listener', error)
            })
        return () => {
            disposed = true
            unlisten?.()
        }
    }, [isTauri, refetchPromotions, registerFocusListener])

    useEffect(() => {
        void trackTauriEvent('screen_view', { name: 'Settings' })
    }, [trackTauriEvent])

    const { theme, themeType } = useTheme()
    const isDarkTheme = themeType === 'dark'
    const beamsBackground = `url(${utils.getAssetUrl(beams)}) no-repeat center center`
    // The beams artwork is light; dim it in dark mode so the header matches the page.
    const headerBackground = isDarkTheme
        ? `linear-gradient(rgba(24, 24, 24, 0.88), rgba(24, 24, 24, 0.88)), ${beamsBackground}`
        : beamsBackground

    const { refreshThemeType } = useThemeType()

    const { t, i18n } = useTranslation()

    const [loading, setLoading] = useState(false)
    const { settings, setSettings } = useSettings()
    const [values, setValues] = useState<ISettings>(settings)
    const [prevValues, setPrevValues] = useState<ISettings>(values)

    const valuesRef = useRef(values)
    useEffect(() => {
        valuesRef.current = values
    }, [values])
    const prevValuesRef = useRef(prevValues)
    useEffect(() => {
        prevValuesRef.current = prevValues
    }, [prevValues])

    const [form] = useForm()
    const lastWebDAVSync = useLiveQuery(
        async () => (showWebDAV ? (await getWebDAVState())?.lastSuccess : undefined),
        [showWebDAV]
    )

    useEffect(() => {
        if (!lastWebDAVSync) return
        void (async () => {
            if (isTauri) (await import('../polyfills/tauri')).invalidateTauriSettingsCache()
            const synced = await utils.getSettings()
            setSettings(synced)
            refreshThemeType()
            if (synced.i18n && _.isEqual(valuesRef.current, prevValuesRef.current)) {
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                await (i18n as any).changeLanguage(synced.i18n)
            }
        })().catch(() => console.warn('Could not refresh synced settings.'))
    }, [i18n, isTauri, lastWebDAVSync, refreshThemeType, setSettings])

    useEffect(() => {
        form.setFieldsValue(values)
    }, [form, values])

    useEffect(() => {
        if (settings) {
            ;(async () => {
                if (isTauri) {
                    const { isEnabled: autostartIsEnabled } = await import('@tauri-apps/plugin-autostart')
                    settings.runAtStartup = await autostartIsEnabled()
                }
                // A settings refresh (SWR revalidates at arbitrary moments)
                // must never clobber unsaved in-progress edits: overwriting
                // `values` here resets the whole form, which reverted a model
                // picked in the combobox back to its stored value.
                if (!_.isEqual(valuesRef.current, prevValuesRef.current)) {
                    return
                }
                setValues(settings)
                setPrevValues(settings)
            })()
        }
    }, [isTauri, settings])

    const onChange = useCallback(
        (changes: Partial<ISettings>, values_: ISettings) => {
            let nextValues = values_
            const shouldRecomputeOpenAIPath =
                values_.provider === 'OpenAI' &&
                (changes.provider !== undefined ||
                    changes.apiModel !== undefined ||
                    (values_.apiModel === CUSTOM_MODEL_ID && changes.customModelName !== undefined))

            if (shouldRecomputeOpenAIPath) {
                const selectedModel =
                    values_.apiModel === CUSTOM_MODEL_ID ? values_.customModelName ?? '' : values_.apiModel
                const recommendedPath = getRecommendedOpenAIAPIPath(selectedModel)
                const normalizedPath =
                    recommendedPath === OPENAI_RESPONSES_API_PATH
                        ? OPENAI_RESPONSES_API_PATH
                        : OPENAI_CHAT_COMPLETIONS_API_PATH
                if (nextValues.apiURLPath !== normalizedPath) {
                    nextValues = {
                        ...nextValues,
                        apiURLPath: normalizedPath,
                    }
                    form.setFieldsValue({
                        apiURLPath: normalizedPath,
                    })
                }
            }

            setValues(nextValues)
        },
        [form]
    )

    const updateSavedForm = useCallback(
        (saved: ISettings, submitted: ISettings) => {
            const edits = Object.fromEntries(
                Object.entries(valuesRef.current).filter(
                    ([key, value]) => !_.isEqual(value, submitted[key as keyof ISettings])
                )
            )
            const next = { ...saved, ...edits }
            form.setFields(settingKeys.map((name) => ({ name, value: next[name] })))
            valuesRef.current = next
            prevValuesRef.current = saved
            setValues(next)
            setPrevValues(saved)
        },
        [form]
    )

    const saveFormSettings = useCallback(
        async (data: ISettings, submitted: ISettings) => {
            if (!showWebDAV) {
                await utils.setSettings(data)
                return data
            }
            // A background pull may have updated other fields after this form was opened.
            const changes = Object.fromEntries(
                Object.entries(data).filter(
                    ([key, value]) => !_.isEqual(value, prevValuesRef.current[key as keyof ISettings])
                )
            )
            return withWebDAVLock(async () => {
                if (isTauri) (await import('../polyfills/tauri')).invalidateTauriSettingsCache()
                if (Object.keys(changes).length) await utils.setSettings(changes)
                const saved = await utils.getSettings()
                updateSavedForm(saved, submitted)
                return saved
            })
        },
        [isTauri, showWebDAV, updateSavedForm]
    )

    const onSubmit = useCallback(
        async (data: ISettings) => {
            const submitted = valuesRef.current
            setLoading(true)
            const oldSettings = await utils.getSettings()
            if (isTauri) {
                try {
                    const {
                        enable: autostartEnable,
                        disable: autostartDisable,
                        isEnabled: autostartIsEnabled,
                    } = await import('@tauri-apps/plugin-autostart')
                    if (data.runAtStartup) {
                        await autostartEnable()
                    } else {
                        await autostartDisable()
                    }
                    data.runAtStartup = await autostartIsEnabled()
                } catch (e) {
                    console.log('err', e)
                }
            }
            const saved = await saveFormSettings(data, submitted)

            if (saved.themeType) {
                refreshThemeType()
            }

            void trackTauriEvent('save_settings')

            toast(t('Saved'), {
                icon: '👍',
                duration: 3000,
            })
            setLoading(false)
            setSettings(saved)
            onSave?.(oldSettings)
        },
        [isTauri, onSave, saveFormSettings, setSettings, refreshThemeType, t, trackTauriEvent]
    )

    const applySyncedSettings = useCallback(
        async (changes: SettingsChanges) => {
            if (!_.isEqual(valuesRef.current, prevValuesRef.current)) {
                throw new SyncError('local-changed')
            }
            const oldSettings = await utils.getSettings()
            await applyWebDAVChanges((await utils.getBrowser()).storage.sync, changes)
            const synced = await utils.getSettings()
            // The form's usual merge would retain members deleted from nested settings.
            form.setFields(settingKeys.map((name) => ({ name, value: synced[name] })))
            setValues(synced)
            setPrevValues(synced)
            setSettings(synced)
            refreshThemeType()
            if (synced.i18n !== oldSettings.i18n) {
                // eslint-disable-next-line @typescript-eslint/no-explicit-any
                await (i18n as any).changeLanguage(synced.i18n)
            }
            onSave?.(oldSettings)
        },
        [form, i18n, onSave, refreshThemeType, setSettings]
    )

    const onBlur = useCallback(async () => {
        if (values.apiKeys && !_.isEqual(values, prevValues)) {
            const saved = await saveFormSettings(values, values)
            if (!showWebDAV) setPrevValues(saved)
        }
    }, [prevValues, saveFormSettings, showWebDAV, values])

    const isDesktopApp = utils.isDesktopApp()

    const styles = useStyles({ theme, themeType, isDesktopApp })

    const [isScrolledToBottom, setIsScrolledToBottom] = useState(false)

    useEffect(() => {
        if (!showFooter) {
            return undefined
        }
        const isOnBottom = () => {
            const scrollTop = document.documentElement.scrollTop

            const windowHeight = window.innerHeight

            const documentHeight = document.documentElement.scrollHeight

            return scrollTop + windowHeight >= documentHeight
        }

        setIsScrolledToBottom(isOnBottom())

        const onScroll = () => {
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
    }, [showFooter])

    const [showBuyMeACoffee, setShowBuyMeACoffee] = useState(false)

    const [activeTab, setActiveTab] = useState('general')

    const [isScrolled, setIsScrolled] = useState(window.scrollY > 0)

    useEffect(() => {
        const onScroll = () => {
            setIsScrolled(window.scrollY > 0)
        }
        window.addEventListener('scroll', onScroll)
        return () => {
            window.removeEventListener('scroll', onScroll)
        }
    }, [])

    const tabsOverrides = {
        Root: {
            style: {
                '& button:hover': {
                    background: 'transparent !important',
                },
            },
        },
        TabList: {
            style: () => ({}),
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            component: function TabsListOverride(props: any) {
                return (
                    <Grid behavior='fluid'>
                        <Cell span={12}>
                            <StyledTabList {...props} />
                        </Cell>
                    </Grid>
                )
            },
        },
    }

    const tabOverrides = {
        TabPanel: {
            style: {
                padding: '0px',
            },
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            component: function TabsListOverride(props: any) {
                return (
                    <Grid>
                        <Cell span={[1, 2, 3]}>
                            <StyledTabPanel {...props} />
                        </Cell>
                    </Grid>
                )
            },
        },
        Tab: {
            style: {
                'color': isDarkTheme ? theme.colors.contentPrimary : theme.colors.black,
                'background': 'transparent',
                ':hover': {
                    background: `${isDarkTheme ? 'rgba(255, 255, 255, 0.08)' : 'rgba(255, 255, 255, 0.35)'} !important`,
                },
                ':active': {
                    background: `${isDarkTheme ? 'rgba(255, 255, 255, 0.12)' : 'rgba(255, 255, 255, 0.45)'} !important`,
                },
            },
        },
    }

    const getI18nPromotionContent = (contentItem: II18nPromotionContentItem) => {
        let c =
            contentItem.content[
                (values.i18n as keyof II18nPromotionContent | undefined) ?? contentItem.fallback_language
            ]
        if (!c) {
            c = contentItem.content[contentItem.fallback_language]
        }
        return c
    }

    const renderI18nPromotionContent = (contentItem: II18nPromotionContentItem) => {
        if (contentItem.format === 'text') {
            return <span>{getI18nPromotionContent(contentItem)}</span>
        }

        if (contentItem.format === 'html') {
            return (
                <div
                    dangerouslySetInnerHTML={{
                        __html: getI18nPromotionContent(contentItem) ?? '',
                    }}
                />
            )
        }

        if (contentItem.format === 'markdown') {
            return <Markdown linkTarget='_blank'>{getI18nPromotionContent(contentItem) ?? ''}</Markdown>
        }

        return <div />
    }

    const [disclaimerAgreeLink, setDisclaimerAgreeLink] = useState<string>()
    const [disclaimerPromotion, setDisclaimerPromotion] = useState<IPromotionItem>()

    const [openaiAPIKeyPromotion, setOpenaiAPIKeyPromotion] = useState<IPromotionItem>()

    useEffect(() => {
        let disposed = false
        let unlisten: UnlistenFn | undefined
        if (openaiAPIKeyPromotionID) {
            setOpenaiAPIKeyPromotion(promotions?.openai_api_key?.find((item) => item.id === openaiAPIKeyPromotionID))
        } else {
            choicePromotionItem(promotions?.openai_api_key).then((item) => {
                if (!disposed) {
                    setOpenaiAPIKeyPromotion(item)
                }
            })
            if (isTauri) {
                registerFocusListener(() => {
                    choicePromotionItem(promotions?.openai_api_key).then((item) => {
                        if (!disposed) {
                            setOpenaiAPIKeyPromotion(item)
                        }
                    })
                })
                    .then((cb) => {
                        if (!cb) {
                            return
                        }
                        if (disposed) {
                            cb()
                            return
                        }
                        unlisten = cb
                    })
                    .catch((error) => {
                        console.error('Failed to set OpenAI promotion focus listener', error)
                    })
            }
        }
        return () => {
            disposed = true
            unlisten?.()
        }
    }, [isTauri, openaiAPIKeyPromotionID, promotions?.openai_api_key, registerFocusListener])

    const [headerPromotion, setHeaderPromotion] = useState<IPromotionItem>()

    useEffect(() => {
        let disposed = false
        let unlisten: UnlistenFn | undefined
        if (headerPromotionID) {
            setHeaderPromotion(promotions?.settings_header?.find((item) => item.id === headerPromotionID))
        } else {
            choicePromotionItem(promotions?.settings_header).then((item) => {
                if (!disposed) {
                    setHeaderPromotion(item)
                }
            })
            if (isTauri) {
                registerFocusListener(() => {
                    choicePromotionItem(promotions?.settings_header).then((item) => {
                        if (!disposed) {
                            setHeaderPromotion(item)
                        }
                    })
                })
                    .then((cb) => {
                        if (!cb) {
                            return
                        }
                        if (disposed) {
                            cb()
                            return
                        }
                        unlisten = cb
                    })
                    .catch((error) => {
                        console.error('Failed to set header promotion focus listener', error)
                    })
            }
        }
        return () => {
            disposed = true
            unlisten?.()
        }
    }, [headerPromotionID, isTauri, promotions?.settings_header, registerFocusListener])

    const { promotionShowed: openaiAPIKeyPromotionShowed, setPromotionShowed: setOpenaiAPIKeyPromotionShowed } =
        usePromotionShowed(openaiAPIKeyPromotion)

    const { setPromotionShowed: setHeaderPromotionShowed } = usePromotionShowed(headerPromotion)

    useEffect(() => {
        setHeaderPromotionShowed(true)
    }, [setHeaderPromotionShowed])

    const {
        promotionNeverDisplay: headerPromotionNeverDisplay,
        setPromotionNeverDisplay: setHeaderPromotionNeverDisplay,
    } = usePromotionNeverDisplay(headerPromotion)

    const isOpenAI = values.provider === 'OpenAI'

    useEffect(() => {
        if (isOpenAI) {
            setOpenaiAPIKeyPromotionShowed(true)
        }
    }, [setOpenaiAPIKeyPromotionShowed, isOpenAI])

    useEffect(() => {
        if (isOpenAI && openaiAPIKeyPromotion) {
            void trackTauriEvent('promotion_view', { id: openaiAPIKeyPromotion.id })
        }
    }, [isOpenAI, openaiAPIKeyPromotion, trackTauriEvent])

    useEffect(() => {
        if (disclaimerPromotion?.id) {
            void trackTauriEvent('promotion_disclaimer_view', { id: disclaimerPromotion.id })
        }
    }, [disclaimerPromotion?.id, trackTauriEvent])

    console.debug('render settings')

    return (
        <div
            style={{
                paddingTop: utils.isBrowserExtensionOptions() ? undefined : '136px',
                paddingBottom: utils.isBrowserExtensionOptions() ? undefined : '32px',
                background: isDesktopApp ? 'transparent' : theme.colors.backgroundPrimary,
                minWidth: isDesktopApp ? 450 : 400,
                maxHeight: utils.isUserscript() ? 'calc(100vh - 32px)' : undefined,
                overflow: utils.isUserscript() ? 'auto' : undefined,
            }}
            data-testid='settings-container'
        >
            <nav
                style={{
                    position: utils.isBrowserExtensionOptions() ? 'sticky' : 'fixed',
                    left: 0,
                    top: 0,
                    zIndex: 999,
                    width: '100%',
                    display: 'flex',
                    flexDirection: 'column',
                    background: headerBackground,
                    boxSizing: 'border-box',
                    boxShadow: isScrolled ? theme.lighting.shadow600 : undefined,
                }}
                data-tauri-drag-region
            >
                <div
                    style={{
                        display: 'flex',
                        flexDirection: 'row',
                        alignItems: 'center',
                        color: isDarkTheme ? theme.colors.contentPrimary : '#333',
                        gap: 10,
                        padding: '15px 25px 0 25px',
                    }}
                >
                    <img width='22' src={utils.getAssetUrl(icon)} alt='logo' />
                    <h2
                        style={{
                            display: 'flex',
                            flexDirection: 'row',
                            alignItems: 'center',
                            gap: 6,
                        }}
                    >
                        NextAI Translator
                        {AppConfig?.version ? (
                            <a
                                href='https://github.com/nextai-translator/nextai-translator/releases'
                                target='_blank'
                                rel='noreferrer'
                                style={linkStyle}
                            >
                                {AppConfig.version}
                            </a>
                        ) : null}
                    </h2>
                    <div
                        style={{
                            flexGrow: 1,
                        }}
                    />
                    <div>
                        <Button
                            kind='secondary'
                            size='mini'
                            onClick={(e) => {
                                e.stopPropagation()
                                setShowBuyMeACoffee(true)
                                void trackTauriEvent('buy_me_a_coffee_clicked')
                            }}
                        >
                            {'❤️  ' + t('Buy me a coffee')}
                        </Button>
                    </div>
                </div>
                <Tabs
                    overrides={tabsOverrides}
                    activeKey={activeTab}
                    onChange={({ activeKey }) => {
                        setActiveTab(activeKey as string)
                    }}
                    fill='fixed'
                    renderAll
                >
                    <Tab
                        title={t('General')}
                        key='general'
                        artwork={() => {
                            return <IoSettingsOutline size={14} />
                        }}
                        overrides={tabOverrides}
                    />
                    {isTauri && (
                        <Tab
                            title={t('Proxy')}
                            key='proxy'
                            artwork={() => {
                                return <TbCloudNetwork size={14} />
                            }}
                            overrides={tabOverrides}
                        />
                    )}
                    <Tab
                        title={t('TTS')}
                        key='tts'
                        artwork={() => {
                            return <RxSpeakerLoud size={14} />
                        }}
                        overrides={tabOverrides}
                    />
                    <Tab
                        title={t('Writing')}
                        key='writing'
                        artwork={() => {
                            return <PiTextbox size={14} />
                        }}
                        overrides={tabOverrides}
                    />
                    <Tab
                        title={t('Shortcuts')}
                        key='shortcuts'
                        artwork={() => {
                            return <BsKeyboard size={14} />
                        }}
                        overrides={{
                            ...tabOverrides,
                            Tab: {
                                ...tabOverrides.Tab,
                                props: {
                                    'data-testid': 'shortcuts',
                                },
                            },
                        }}
                    />
                    {showWebDAV && <Tab title={t('WebDAV Sync')} key='webdav' overrides={tabOverrides} />}
                </Tabs>
            </nav>
            {headerPromotion && !headerPromotionNeverDisplay && (
                <div
                    className={styles.headerPromotion}
                    onClick={(e) => {
                        if ((e.target as HTMLElement).tagName === 'A') {
                            const href = (e.target as HTMLAnchorElement).href
                            if (href && href.startsWith('http')) {
                                e.preventDefault()
                                e.stopPropagation()
                                setDisclaimerPromotion(headerPromotion)
                                setDisclaimerAgreeLink(href)
                            }
                        }
                    }}
                >
                    <Notification
                        overrides={{
                            Body: {
                                style: {
                                    width: 'auto',
                                    fontSize: '12px',
                                    lineHeight: '1.6',
                                    marginTop: '10px',
                                    marginBottom: '0px',
                                    paddingLeft: '14px',
                                    paddingRight: '8px',
                                    paddingTop: '6px',
                                    paddingBottom: '6px',
                                    color: theme.colors.contentPrimary,
                                },
                            },
                        }}
                        closeable={headerPromotion.can_never_display}
                        onClose={() => {
                            setHeaderPromotionNeverDisplay(true)
                        }}
                    >
                        {renderI18nPromotionContent(headerPromotion.promotion)}
                    </Notification>
                </div>
            )}
            {!isDesktopApp && (
                <div
                    style={{
                        padding: '20px 25px 0px 25px',
                        color: theme.colors.contentPrimary,
                    }}
                >
                    {t(
                        'It is recommended to download the desktop application of NextAI Translator to enjoy the wonderful experience of word translation in all software!'
                    )}{' '}
                    <a
                        target='_blank'
                        href={
                            values?.i18n?.toLowerCase().includes('zh')
                                ? 'https://github.com/nextai-translator/nextai-translator/blob/main/README-CN.md#%E5%AE%89%E8%A3%85'
                                : 'https://github.com/nextai-translator/nextai-translator#installation'
                        }
                        rel='noreferrer'
                        style={{
                            color: theme.colors.linkText,
                        }}
                    >
                        {t('Download Link')}
                    </a>
                </div>
            )}
            {showWebDAV && (
                <div hidden={activeTab !== 'webdav'} style={{ padding: '20px 25px' }}>
                    <WebDAVSettings
                        disabled={loading || !_.isEqual(values, prevValues)}
                        applySettings={applySyncedSettings}
                    />
                </div>
            )}
            <Form
                autoComplete='off'
                autoCapitalize='off'
                form={form}
                style={{
                    display: activeTab === 'webdav' ? 'none' : undefined,
                    padding: '20px 25px',
                    paddingBottom: utils.isBrowserExtensionOptions() ? 0 : undefined,
                }}
                onFinish={onSubmit}
                initialValues={values}
                onValuesChange={onChange}
            >
                <div>
                    <div
                        style={{
                            display: activeTab === 'general' ? 'block' : 'none',
                        }}
                    >
                        <FormItem name='i18n' label={t('i18n')}>
                            <Ii18nSelector onBlur={onBlur} />
                        </FormItem>
                        <FormItem
                            name='provider'
                            label={
                                <div
                                    style={{
                                        display: 'flex',
                                        flexDirection: 'row',
                                        alignItems: 'center',
                                        gap: 10,
                                    }}
                                >
                                    {t('Default service provider')}
                                    {openaiAPIKeyPromotion !== undefined && !openaiAPIKeyPromotionShowed && (
                                        <div
                                            style={{
                                                width: '0.45rem',
                                                height: '0.45rem',
                                                borderRadius: '50%',
                                                backgroundColor: theme.colors.warning300,
                                            }}
                                        />
                                    )}
                                </div>
                            }
                            required
                            caption={
                                values.provider === 'Ollama' ? (
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href='https://github.com/ollama/ollama#ollama'
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            Ollama Homepage
                                        </a>{' '}
                                        {t('to learn how to install and setup.')}
                                    </div>
                                ) : undefined
                            }
                        >
                            <ProviderSelector
                                hasPromotion={openaiAPIKeyPromotion !== undefined && !openaiAPIKeyPromotionShowed}
                            />
                        </FormItem>
                        <div
                            style={{
                                display: values.provider === 'Ollama' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                name='ollamaAPIURL'
                                label={t('API URL')}
                                required={values.provider === 'Ollama'}
                                caption={t('Generally, there is no need to modify this item.')}
                            >
                                <Input size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='ollamaModelLifetimeInMemory'
                                label={t('The survival time of the Ollama model in memory')}
                                required={values.provider === 'Ollama'}
                            >
                                <DurationPicker size='compact' />
                            </FormItem>
                            <FormItem
                                name='ollamaAPIModel'
                                label={t('API Model')}
                                required={values.provider === 'Ollama'}
                                caption={
                                    <div>
                                        <div>
                                            {t(
                                                'Model needs to first use the `ollama pull` command to download locally, please view all models from this page:'
                                            )}{' '}
                                            <a
                                                target='_blank'
                                                href='https://ollama.com/library'
                                                rel='noreferrer'
                                                style={linkStyle}
                                            >
                                                Models
                                            </a>
                                        </div>
                                    </div>
                                }
                            >
                                <APIModelSelector provider='Ollama' currentProvider={values.provider} onBlur={onBlur} />
                            </FormItem>
                            <div
                                style={{
                                    display: values.ollamaAPIModel === CUSTOM_MODEL_ID ? 'block' : 'none',
                                }}
                            >
                                <FormItem
                                    name='ollamaCustomModelName'
                                    label={t('Custom Model Name')}
                                    required={values.provider === 'Ollama' && values.ollamaAPIModel === CUSTOM_MODEL_ID}
                                >
                                    <Input autoComplete='off' size='compact' />
                                </FormItem>
                            </div>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'Groq' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'Groq'}
                                name='groqAPIKey'
                                label='Groq API Key'
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href='https://console.groq.com/keys'
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            GroqCloud
                                        </a>{' '}
                                        {t('to get your API Key.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem name='groqAPIModel' label={t('API Model')} required={values.provider === 'Groq'}>
                                <APIModelSelector
                                    provider='Groq'
                                    currentProvider={values.provider}
                                    apiKey={values.groqAPIKey}
                                    onBlur={onBlur}
                                />
                            </FormItem>
                            <div
                                style={{
                                    display: values.groqAPIModel === CUSTOM_MODEL_ID ? 'block' : 'none',
                                }}
                            >
                                <FormItem
                                    name='groqCustomModelName'
                                    label={t('Custom Model Name')}
                                    required={values.provider === 'Groq' && values.groqAPIModel === CUSTOM_MODEL_ID}
                                >
                                    <Input autoComplete='off' size='compact' />
                                </FormItem>
                            </div>
                            <FormItem
                                name='groqAPIURL'
                                label={t('API URL')}
                                required={values.provider === 'Groq'}
                                caption={t('Generally, there is no need to modify this item.')}
                            >
                                <Input size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='groqAPIURLPath'
                                label={t('API URL Path')}
                                required={values.provider === 'Groq'}
                                caption={t('Generally, there is no need to modify this item.')}
                            >
                                <Input size='compact' onBlur={onBlur} />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'Claude' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'Claude'}
                                name='claudeAPIKey'
                                label='Claude API Key'
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href='https://console.anthropic.com/settings/keys'
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            Anthropic Console
                                        </a>{' '}
                                        {t('to get your API Key.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='claudeAPIModel'
                                label={t('API Model')}
                                required={values.provider === 'Claude'}
                            >
                                <APIModelSelector
                                    provider='Claude'
                                    currentProvider={values.provider}
                                    apiKey={values.claudeAPIKey}
                                    onBlur={onBlur}
                                />
                            </FormItem>
                            <div
                                style={{
                                    display: values.claudeAPIModel === CUSTOM_MODEL_ID ? 'block' : 'none',
                                }}
                            >
                                <FormItem
                                    name='claudeCustomModelName'
                                    label={t('Custom Model Name')}
                                    required={values.provider === 'Claude' && values.claudeAPIModel === CUSTOM_MODEL_ID}
                                >
                                    <Input autoComplete='off' size='compact' />
                                </FormItem>
                            </div>
                            <FormItem name='claudeThinking' label={t('Enable Extended Thinking')}>
                                <MyCheckbox onBlur={onBlur} />
                            </FormItem>
                            <div
                                style={{
                                    display: values.claudeThinking ? 'block' : 'none',
                                }}
                            >
                                <FormItem name='claudeThinkingLevel' label={t('Thinking Level')}>
                                    <ThinkingLevelSelector onBlur={onBlur} />
                                </FormItem>
                            </div>
                            <FormItem
                                name='claudeAPIURL'
                                label={t('API URL')}
                                required={values.provider === 'Claude'}
                                caption={t('Generally, there is no need to modify this item.')}
                            >
                                <Input size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='claudeAPIURLPath'
                                label={t('API URL Path')}
                                required={values.provider === 'Claude'}
                                caption={t('Generally, there is no need to modify this item.')}
                            >
                                <Input size='compact' onBlur={onBlur} />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'Kimi' && utils.isDesktopApp() ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'Kimi' && utils.isDesktopApp()}
                                name='kimiRefreshToken'
                                label='Kimi Refresh Token'
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href={
                                                values?.i18n?.toLowerCase().includes('zh')
                                                    ? 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/kimi-cn.md'
                                                    : 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/kimi.md'
                                            }
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            Tutorial
                                        </a>{' '}
                                        {t('to get your refresh_token.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                required={values.provider === 'Kimi' && utils.isDesktopApp()}
                                name='kimiAccessToken'
                                label='Kimi Access Token'
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href={
                                                values?.i18n?.toLowerCase().includes('zh')
                                                    ? 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/kimi-cn.md'
                                                    : 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/kimi.md'
                                            }
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            Tutorial
                                        </a>{' '}
                                        {t('to get your access_token.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'ChatGLM' && utils.isDesktopApp() ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'ChatGLM' && utils.isDesktopApp()}
                                name='chatglmRefreshToken'
                                label={`${t('ChatGLM')} Refresh Token`}
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href={
                                                values?.i18n?.toLowerCase().includes('zh')
                                                    ? 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/chatglm-cn.md'
                                                    : 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/chatglm.md'
                                            }
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            Tutorial
                                        </a>{' '}
                                        {t('to get your refresh_token.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                required={values.provider === 'ChatGLM' && utils.isDesktopApp()}
                                name='chatglmAccessToken'
                                label={`${t('ChatGLM')} Token`}
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href={
                                                values?.i18n?.toLowerCase().includes('zh')
                                                    ? 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/chatglm-cn.md'
                                                    : 'https://github.com/nextai-translator/nextai-translator/blob/main/docs/chatglm.md'
                                            }
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            Tutorial
                                        </a>{' '}
                                        {t('to get your token.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'Gemini' ? 'block' : 'none',
                            }}
                        >
                            <FormItem name='geminiAPIURL' label={t('API URL')} required={values.provider === 'Gemini'}>
                                <Input size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                required={values.provider === 'Gemini'}
                                name='geminiAPIKey'
                                label='Gemini API Key'
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href='https://makersuite.google.com/app/apikey'
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            Google AI Studio
                                        </a>{' '}
                                        {t('to get your API Key.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='geminiAPIModel'
                                label={t('API Model')}
                                required={values.provider === 'Gemini'}
                            >
                                <APIModelSelector
                                    provider='Gemini'
                                    currentProvider={values.provider}
                                    apiKey={values.geminiAPIKey}
                                    onBlur={onBlur}
                                />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'Cohere' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'Cohere'}
                                name='cohereAPIKey'
                                label='Cohere API Key'
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href='https://dashboard.cohere.com/api-keys'
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            Cohere Dashboard
                                        </a>{' '}
                                        {t('to get your API Key.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='cohereAPIModel'
                                label={t('API Model')}
                                required={values.provider === 'Cohere'}
                            >
                                <APIModelSelector
                                    provider='Cohere'
                                    currentProvider={values.provider}
                                    apiKey={values.cohereAPIKey}
                                    onBlur={onBlur}
                                />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'DeepSeek' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'DeepSeek'}
                                name='deepSeekAPIKey'
                                label='DeepSeek API Key'
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href='https://platform.deepseek.com/api_keys'
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            DeepSeek Dashboard
                                        </a>{' '}
                                        {t('to get your API Key.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='deepSeekAPIModel'
                                label={t('API Model')}
                                required={values.provider === 'DeepSeek'}
                            >
                                <APIModelSelector
                                    provider='DeepSeek'
                                    currentProvider={values.provider}
                                    apiKey={values.deepSeekAPIKey}
                                    onBlur={onBlur}
                                />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'OpenAI' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'OpenAI'}
                                name='apiKeys'
                                label={t('API Key')}
                                caption={
                                    <div
                                        style={{
                                            display: 'flex',
                                            flexDirection: 'column',
                                            gap: 3,
                                        }}
                                    >
                                        <div>
                                            {t('Go to the')}{' '}
                                            <a
                                                target='_blank'
                                                href='https://platform.openai.com/account/api-keys'
                                                rel='noreferrer'
                                                style={linkStyle}
                                            >
                                                {t('OpenAI page')}
                                            </a>{' '}
                                            {t(
                                                'to get your API Key. You can separate multiple API Keys with English commas to achieve quota doubling and load balancing.'
                                            )}
                                        </div>
                                        {openaiAPIKeyPromotion && (
                                            <div className={styles.promotion}>
                                                <div
                                                    onClick={(e) => {
                                                        if ((e.target as HTMLElement).tagName === 'A') {
                                                            const href = (e.target as HTMLAnchorElement).href
                                                            if (href && href.startsWith('http')) {
                                                                e.preventDefault()
                                                                e.stopPropagation()
                                                                setDisclaimerPromotion(openaiAPIKeyPromotion)
                                                                setDisclaimerAgreeLink(href)
                                                            }
                                                        }
                                                    }}
                                                >
                                                    {renderI18nPromotionContent(openaiAPIKeyPromotion.promotion)}
                                                </div>
                                                {openaiAPIKeyPromotion.configuration_doc_link && (
                                                    <div
                                                        style={{
                                                            display: 'flex',
                                                            flexDirection: 'row',
                                                            alignItems: 'center',
                                                            gap: 3,
                                                        }}
                                                    >
                                                        <IoIosHelpCircleOutline size={12} />
                                                        <a
                                                            href={openaiAPIKeyPromotion.configuration_doc_link}
                                                            target='_blank'
                                                            rel='noreferrer'
                                                        >
                                                            {t('How to Use')}
                                                        </a>
                                                    </div>
                                                )}
                                            </div>
                                        )}
                                    </div>
                                }
                            >
                                <Input
                                    autoFocus={!openaiAPIKeyPromotion}
                                    type='password'
                                    size='compact'
                                    name='apiKey'
                                    onBlur={onBlur}
                                />
                            </FormItem>
                            <FormItem
                                name='noModelsAPISupport'
                                label={t('No models API support')}
                                caption={t(
                                    "Some providers claiming to be compatible with OpenAI's API do not actually support OpenAI's standard model API. Therefore, we have no choice but to offer this option. If you choose this option (and then need to click the save button), we will not attempt to dynamically fetch the latest model list from the model API, but will only use a fixed model list and custom models."
                                )}
                            >
                                <MyCheckbox onBlur={onBlur} />
                            </FormItem>
                            <FormItem name='apiModel' label={t('API Model')} required={values.provider === 'OpenAI'}>
                                <APIModelSelector
                                    provider='OpenAI'
                                    currentProvider={values.provider}
                                    apiKey={values.apiKeys}
                                    onBlur={onBlur}
                                />
                            </FormItem>
                            <div
                                style={{
                                    display: values.apiModel === CUSTOM_MODEL_ID ? 'block' : 'none',
                                }}
                            >
                                <FormItem
                                    name='customModelName'
                                    label={t('Custom Model Name')}
                                    required={values.provider === 'OpenAI' && values.apiModel === CUSTOM_MODEL_ID}
                                >
                                    <Input autoComplete='off' size='compact' />
                                </FormItem>
                            </div>
                            <FormItem name='apiURL' label={t('API URL')} required={values.provider === 'OpenAI'}>
                                <Input size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='apiURLPath'
                                label={t('API URL Path')}
                                required={values.provider === 'OpenAI'}
                            >
                                <Input size='compact' />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'Azure' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'Azure'}
                                name='azureAPIKeys'
                                label={t('API Key')}
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href='https://learn.microsoft.com/en-us/azure/cognitive-services/openai/chatgpt-quickstart?tabs=command-line&pivots=rest-api#retrieve-key-and-endpoint'
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            {t('Azure OpenAI Service page')}
                                        </a>{' '}
                                        {t(
                                            'to get your API Key. You can separate multiple API Keys with English commas to achieve quota doubling and load balancing.'
                                        )}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='azureAPIModel'
                                label={t('API Model')}
                                required={values.provider === 'Azure'}
                            >
                                <APIModelSelector
                                    provider='Azure'
                                    currentProvider={values.provider}
                                    apiKey={values.azureAPIKeys}
                                    onBlur={onBlur}
                                />
                            </FormItem>
                            <FormItem name='azureAPIURL' label={t('API URL')} required={values.provider === 'Azure'}>
                                <Input size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='azureAPIURLPath'
                                label={t('API URL Path')}
                                required={values.provider === 'Azure'}
                            >
                                <Input size='compact' />
                            </FormItem>
                            <FormItem name='azMaxWords' label='Max Tokens' required={values.provider === 'Azure'}>
                                <NumberInput size='compact' />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'ChatGPT' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                name='chatgptModel'
                                label={t('API Model')}
                                required={values.provider === 'ChatGPT'}
                            >
                                <APIModelSelector
                                    provider='ChatGPT'
                                    currentProvider={values.provider}
                                    onBlur={onBlur}
                                />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'MiniMax' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                name='miniMaxAPIURL'
                                label={t('API URL')}
                                required={values.provider === 'MiniMax'}
                            >
                                <MiniMaxAPIURLSelector onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                required={values.provider === 'MiniMax'}
                                name='miniMaxAPIKey'
                                label='MiniMax API Key'
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href={
                                                values.miniMaxAPIURL === utils.miniMaxChinaAPIURL
                                                    ? 'https://platform.minimaxi.com/user-center/basic-information/interface-key'
                                                    : 'https://platform.minimax.io/user-center/basic-information/interface-key'
                                            }
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            {t('MiniMax page')}
                                        </a>{' '}
                                        {t('to get your API Key.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='miniMaxAPIModel'
                                label={t('API Model')}
                                required={values.provider === 'MiniMax'}
                            >
                                <APIModelSelector
                                    provider='MiniMax'
                                    currentProvider={values.provider}
                                    onBlur={onBlur}
                                    apiKey={values.miniMaxAPIKey}
                                />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'Moonshot' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'Moonshot'}
                                name='moonshotAPIKey'
                                label='Moonshot API Key'
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href='https://www.moonshot.cn/'
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            Moonshot Page
                                        </a>{' '}
                                        {t('to get your API Key.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='moonshotAPIModel'
                                label={t('API Model')}
                                required={values.provider === 'Moonshot'}
                            >
                                <APIModelSelector
                                    provider='Moonshot'
                                    currentProvider={values.provider}
                                    onBlur={onBlur}
                                    apiKey={values.moonshotAPIKey}
                                />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'Cerebras' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'Cerebras'}
                                name='cerebrasAPIKey'
                                label='Cerebras API Key'
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href='https://cloud.cerebras.ai/'
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            Cerebras Page
                                        </a>{' '}
                                        {t('to get your API Key.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='cerebrasAPIModel'
                                label={t('API Model')}
                                required={values.provider === 'Cerebras'}
                            >
                                <APIModelSelector
                                    provider='Cerebras'
                                    currentProvider={values.provider}
                                    apiKey={values.cerebrasAPIKey}
                                    onBlur={onBlur}
                                />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'TeamoRouter' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'TeamoRouter'}
                                name='teamoRouterAPIKey'
                                label='TeamoRouter API Key'
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href='https://teamorouter.com/?utm_source=nextai_translator&utm_medium=referral&utm_campaign=ai_directory'
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            TeamoRouter Page
                                        </a>{' '}
                                        {t('to get your API Key.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='teamoRouterAPIModel'
                                label={t('API Model')}
                                required={values.provider === 'TeamoRouter'}
                            >
                                <APIModelSelector
                                    provider='TeamoRouter'
                                    currentProvider={values.provider}
                                    apiKey={values.teamoRouterAPIKey}
                                    onBlur={onBlur}
                                />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'OpenRouter' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'OpenRouter'}
                                name='openRouterAPIKey'
                                label='OpenRouter API Key'
                                caption={
                                    <div>
                                        {t('Go to the')}{' '}
                                        <a
                                            target='_blank'
                                            href='https://openrouter.ai/settings/keys'
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            OpenRouter Page
                                        </a>{' '}
                                        {t('to get your API Key.')}
                                    </div>
                                }
                            >
                                <Input autoFocus type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='openRouterAPIModel'
                                label={t('API Model')}
                                required={values.provider === 'OpenRouter'}
                            >
                                <APIModelSelector
                                    provider='OpenRouter'
                                    currentProvider={values.provider}
                                    apiKey={values.openRouterAPIKey}
                                    onBlur={onBlur}
                                />
                            </FormItem>
                        </div>
                        <div
                            style={{
                                display: values.provider === 'LiteLLM' ? 'block' : 'none',
                            }}
                        >
                            <FormItem
                                required={values.provider === 'LiteLLM'}
                                name='liteLLMAPIURL'
                                label={t('API URL')}
                                caption='The base URL of your LiteLLM proxy server, e.g. http://localhost:4000'
                            >
                                <Input autoFocus size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                required={values.provider === 'LiteLLM'}
                                name='liteLLMAPIKey'
                                label='LiteLLM API Key'
                                caption='Your LiteLLM proxy virtual key or master key. Leave blank if your proxy has no authentication.'
                            >
                                <Input type='password' size='compact' onBlur={onBlur} />
                            </FormItem>
                            <FormItem
                                name='liteLLMAPIModel'
                                label={t('API Model')}
                                required={values.provider === 'LiteLLM'}
                            >
                                <APIModelSelector
                                    provider='LiteLLM'
                                    currentProvider={values.provider}
                                    apiKey={values.liteLLMAPIKey}
                                    onBlur={onBlur}
                                />
                            </FormItem>
                        </div>
                        <FormItem
                            name='thinkingEnabled'
                            label={t('Enable Thinking')}
                            caption={t(
                                'Disable thinking for faster translations. Reasoning models think by default, which significantly slows down simple tasks.'
                            )}
                        >
                            <MyCheckbox onBlur={onBlur} />
                        </FormItem>
                        <FormItem name='defaultTranslateMode' label={t('Default Action')}>
                            <TranslateModeSelector onBlur={onBlur} />
                        </FormItem>
                        <PerActionModelConfig settings={values} />
                        <FormItem name='defaultTargetLanguage' label={t('Default target language')}>
                            <LanguageSelector onBlur={onBlur} />
                        </FormItem>
                        <FormItem name='languageDetectionEngine' label={t('Language detection engine')}>
                            <LanguageDetectionEngineSelector onBlur={onBlur} />
                        </FormItem>
                        <FormItem name='themeType' label={t('Theme')}>
                            <ThemeTypeSelector onBlur={onBlur} />
                        </FormItem>
                        <FormItem
                            style={{
                                display: isDesktopApp ? 'block' : 'none',
                            }}
                            name='enableBackgroundBlur'
                            label={t('Window background blur')}
                            caption={t(
                                "If the window background blur effect is enabled, please ensure to set the 'Theme' to 'Follow the System', as it is currently not possible to manually switch between light and dark themes when the window background blur is active."
                            )}
                        >
                            <MyCheckbox onBlur={onBlur} />
                        </FormItem>
                        <FormItem
                            name='fontSize'
                            label={t('Font size')}
                            caption={t('Controls the font size of the input box and the translation text.')}
                        >
                            <NumberInput min={8} max={40} step={1} />
                        </FormItem>
                        <FormItem
                            name='uiFontSize'
                            label={t('UI font size')}
                            caption={t('Controls the font size of the app interface (toolbar, menus, labels).')}
                        >
                            <NumberInput min={8} max={24} step={1} />
                        </FormItem>
                        <FormItem
                            name='alwaysShowIcons'
                            label={t('Show icon when text is selected')}
                            caption={
                                isDesktopApp && (
                                    <div
                                        style={{
                                            display: 'flex',
                                            alignItems: 'center',
                                            gap: 6,
                                        }}
                                    >
                                        {t(
                                            'It is highly recommended to disable this feature and use the Clip Extension'
                                        )}
                                        <a
                                            href='https://github.com/nextai-translator/nextai-translator/blob/main/CLIP-EXTENSIONS.md'
                                            target='_blank'
                                            rel='noreferrer'
                                            style={linkStyle}
                                        >
                                            {t('Clip Extension')}
                                        </a>
                                    </div>
                                )
                            }
                        >
                            <MyCheckbox onBlur={onBlur} />
                        </FormItem>
                        <FormItem name='autoTranslate' label={t('Auto Translate')}>
                            <AutoTranslateCheckbox onBlur={onBlur} />
                        </FormItem>
                        <FormItem
                            style={{
                                display: isDesktopApp ? 'block' : 'none',
                            }}
                            name='restorePreviousPosition'
                            label={t('Fixed Position')}
                        >
                            <RestorePreviousPositionCheckbox onBlur={onBlur} />
                        </FormItem>
                        <FormItem name='selectInputElementsText' label={t('Word selection in input')}>
                            <SelectInputElementsCheckbox onBlur={onBlur} />
                        </FormItem>
                        {isTauri && (
                            <FormItem name='runAtStartup' label={t('Run at startup')}>
                                <RunAtStartupCheckbox onBlur={onBlur} />
                            </FormItem>
                        )}
                        <FormItem
                            style={{
                                display: isDesktopApp ? 'block' : 'none',
                            }}
                            name='hideTheIconInTheDock'
                            label={isMacOS ? t('Hide the icon in the Dock bar') : t('Hide the icon in the taskbar')}
                        >
                            <MyCheckbox onBlur={onBlur} />
                        </FormItem>
                        <FormItem
                            style={{
                                display: isDesktopApp ? 'block' : 'none',
                            }}
                            name='autoHideWindowWhenOutOfFocus'
                            label={t('Auto hide window when out of focus')}
                        >
                            <MyCheckbox onBlur={onBlur} />
                        </FormItem>
                        <FormItem
                            name='useCompactLookup'
                            label={t('Compact inline lookup mode')}
                            caption={t(
                                'When enabled, text selection translation shows a compact popup with only the translated result'
                            )}
                        >
                            <UseCompactLookupCheckbox onBlur={onBlur} />
                        </FormItem>
                        <FormItem
                            style={{
                                display: isDesktopApp ? 'block' : 'none',
                            }}
                            name='automaticCheckForUpdates'
                            label={t('Automatic check for updates')}
                        >
                            <MyCheckbox onBlur={onBlur} />
                        </FormItem>
                        <FormItem
                            style={{
                                display: isDesktopApp ? 'block' : 'none',
                            }}
                            name='disableCollectingStatistics'
                            label={t('disable collecting statistics')}
                        >
                            <MyCheckbox onBlur={onBlur} />
                        </FormItem>
                    </div>
                    <div
                        style={{
                            display: isTauri && activeTab === 'proxy' ? 'block' : 'none',
                        }}
                    >
                        <FormItem name={['proxy', 'enabled']} label={t('Enabled')}>
                            <MyCheckbox />
                        </FormItem>
                        <FormItem name={['proxy', 'protocol']} label={t('Protocol')}>
                            <ProxyProtocolSelector />
                        </FormItem>
                        <FormItem name={['proxy', 'server']} label={t('Server')}>
                            <Input size='compact' />
                        </FormItem>
                        <FormItem name={['proxy', 'port']} label={t('Port')}>
                            <Input type='number' size='compact' />
                        </FormItem>
                        <FormItem name={['proxy', 'basicAuth', 'username']} label={t('Username')}>
                            <Input size='compact' />
                        </FormItem>
                        <FormItem name={['proxy', 'basicAuth', 'password']} label={t('Password')}>
                            <Input type='password' size='compact' />
                        </FormItem>
                        <FormItem name={['proxy', 'noProxy']} label={t('No proxy')}>
                            <Textarea size='compact' />
                        </FormItem>
                        <ProxyTester proxy={values.proxy} />
                    </div>
                    <div
                        style={{
                            display: activeTab === 'tts' ? 'block' : 'none',
                        }}
                    >
                        <FormItem
                            name='readSelectedWordsFromInputElementsText'
                            label={t('Read the selected words in input')}
                        >
                            <ReadSelectedWordsFromInputElementsCheckbox onBlur={onBlur} />
                        </FormItem>
                        <FormItem name='tts' label={t('TTS')}>
                            <TTSVoicesSettings onBlur={onBlur} />
                        </FormItem>
                    </div>
                    <div
                        style={{
                            display: activeTab === 'writing' ? 'block' : 'none',
                        }}
                    >
                        <FormItem
                            style={{
                                display: isDesktopApp ? 'block' : 'none',
                            }}
                            name='writingTargetLanguage'
                            label={t('Writing target language')}
                        >
                            <LanguageSelector onBlur={onBlur} />
                        </FormItem>
                        <FormItem
                            style={{
                                display: isDesktopApp ? 'block' : 'none',
                            }}
                            name='writingHotkey'
                            label={t('Writing Hotkey')}
                            caption={t(
                                'Press this shortcut key in the input box of any application, and the text already entered in the input box will be automatically translated into the writing target language.'
                            )}
                        >
                            <HotkeyRecorder onBlur={onBlur} testId='writing-hotkey-recorder' />
                        </FormItem>
                        <FormItem
                            style={{
                                display: isDesktopApp ? 'block' : 'none',
                            }}
                            name='writingNewlineHotkey'
                            label={t('Writing line break shortcut')}
                            caption={t('When writing, which key should be pressed when encountering a line break?')}
                        >
                            <HotkeyRecorder onBlur={onBlur} testId='writing-newline-hotkey-recorder' />
                        </FormItem>
                    </div>
                    <div
                        style={{
                            display: activeTab === 'shortcuts' ? 'block' : 'none',
                        }}
                    >
                        <FormItem name='hotkey' label={t('Hotkey')}>
                            <HotkeyRecorder onBlur={onBlur} testId='hotkey-recorder' />
                        </FormItem>
                        <FormItem name='displayWindowHotkey' label={t('Display window Hotkey')}>
                            <HotkeyRecorder onBlur={onBlur} testId='display-window-hotkey-recorder' />
                        </FormItem>
                        <FormItem
                            style={{
                                display: isDesktopApp ? 'block' : 'none',
                            }}
                            name='ocrHotkey'
                            label={t('OCR Hotkey')}
                        >
                            <HotkeyRecorder onBlur={onBlur} testId='ocr-hotkey-recorder' />
                        </FormItem>
                        <FormItem
                            style={{
                                display: isDesktopApp ? 'block' : 'none',
                            }}
                            name='quickTranslatorHotkey'
                            label={t('Quick Translator Hotkey')}
                            caption={t(
                                'Open a non-activating panel that auto-detects the word or sentence you are reading.'
                            )}
                        >
                            <HotkeyRecorder onBlur={onBlur} testId='quick-translator-hotkey-recorder' />
                        </FormItem>
                    </div>
                </div>
                <div
                    style={{
                        position: utils.isBrowserExtensionOptions() ? 'sticky' : 'fixed',
                        bottom: '7px',
                        right: '25px',
                        paddingBottom: utils.isBrowserExtensionOptions() ? '10px' : undefined,
                        display: 'flex',
                        alignItems: 'center',
                        flexDirection: 'row',
                        zIndex: 1000,
                        gap: 10,
                    }}
                >
                    <div
                        style={{
                            marginRight: 'auto',
                        }}
                    />
                    <Button isLoading={loading} size='mini' startEnhancer={<IoIosSave size={12} />}>
                        {t('Save')}
                    </Button>
                </div>
                <Toaster />
            </Form>
            {showFooter && (
                <div
                    className={styles.footer}
                    style={{
                        boxShadow: isScrolledToBottom ? undefined : theme.lighting.shadow700,
                    }}
                />
            )}
            <Modal
                isOpen={showBuyMeACoffee}
                onClose={() => setShowBuyMeACoffee(false)}
                closeable
                size='auto'
                autoFocus
                animate
            >
                <ModalHeader
                    style={{
                        display: 'flex',
                        flexDirection: 'column',
                        alignItems: 'center',
                    }}
                >
                    {'❤️  ' + t('Buy me a coffee')}
                </ModalHeader>
                <ModalBody>
                    <div
                        style={{
                            display: 'flex',
                            flexDirection: 'column',
                            alignItems: 'center',
                            gap: 10,
                        }}
                    >
                        <div>{t('If you find this tool helpful, you can buy me a cup of coffee.')}</div>
                        <div>
                            <img width='330' src={wechat} />
                        </div>
                        <div>
                            <img width='330' src={alipay} />
                        </div>
                    </div>
                </ModalBody>
            </Modal>
            <Modal
                isOpen={!!disclaimerPromotion}
                onClose={() => setDisclaimerPromotion(undefined)}
                closeable
                size='auto'
                autoFocus
                animate
            >
                <ModalHeader>{t('Disclaimer')}</ModalHeader>
                <ModalBody className={styles.disclaimer}>
                    {disclaimerPromotion ? renderI18nPromotionContent(disclaimerPromotion.disclaimer) : ''}
                </ModalBody>
                <ModalFooter>
                    <ModalButton
                        size='compact'
                        kind='tertiary'
                        onClick={(e: React.MouseEvent<HTMLButtonElement>) => {
                            e.preventDefault()
                            e.stopPropagation()
                            setDisclaimerPromotion(undefined)
                        }}
                    >
                        {t('Disagree')}
                    </ModalButton>
                    <ModalButton
                        size='compact'
                        onClick={(e: React.MouseEvent<HTMLButtonElement>) => {
                            e.stopPropagation()
                            e.preventDefault()
                            if (isTauri) {
                                void trackTauriEvent('promotion_clicked', { id: openaiAPIKeyPromotion?.id ?? '' })
                                if (disclaimerAgreeLink) {
                                    void import('@tauri-apps/plugin-shell')
                                        .then(({ open }) => open(disclaimerAgreeLink))
                                        .catch((error) => {
                                            console.error('Failed to open disclaimer link', error)
                                        })
                                }
                            } else {
                                window.open(disclaimerAgreeLink)
                            }
                        }}
                    >
                        {t('Agree and continue')}
                    </ModalButton>
                </ModalFooter>
            </Modal>
        </div>
    )
}
