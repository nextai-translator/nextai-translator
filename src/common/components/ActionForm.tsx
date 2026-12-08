import { useTranslation } from 'react-i18next'
import { ICreateActionOption, IUpdateActionOption } from '../internal-services/action'
import { Action } from '../internal-services/db'
import { createForm } from './Form'
import { Input } from 'baseui-sd/input'
import { Textarea } from 'baseui-sd/textarea'
import { Button } from 'baseui-sd/button'
import { useCallback, useEffect, useMemo, useState } from 'react'
import { actionService } from '../services/action'
import { createUseStyles } from 'react-jss'
import { IThemedStyleProps } from '../types'
import { useTheme } from '../hooks/useTheme'
import { useSettings } from '../hooks/useSettings'
import { CUSTOM_MODEL_ID } from '../constants'
import { Provider } from '../engines'
import { ThinkingLevel } from '../engines/interfaces'
import { getCachedModelCapabilitiesSync } from '../engines/model-cache'
import {
    clampThinkingLevel,
    formatThinkingLevelLabel,
    normalizeModelId,
    resolveActionThinking,
    resolveModelThinkingSpec,
} from '../engines/model-capabilities'
import { defaultGeminiAPIURL } from '../utils'
import { IconPicker } from './IconPicker'
import { RenderingFormatSelector } from './RenderingFormatSelector'
import { ProviderSelector } from './Settings'
import { Checkbox } from 'baseui-sd/checkbox'
import { Select } from 'baseui-sd/select'

const useStyles = createUseStyles({
    placeholder: (props: IThemedStyleProps) => ({
        color: props.theme.colors.positive,
    }),
    promptCaptionContainer: () => ({
        'lineHeight': 1.8,
        '& *': {
            '-ms-user-select': 'text',
            '-webkit-user-select': 'text',
            'user-select': 'text',
        },
    }),
    placeholderCaptionContainer: () => ({
        listStyle: 'square',
        margin: 0,
        padding: 0,
        marginTop: 10,
        paddingInlineStart: 20,
    }),
})

export interface IActionFormProps {
    action?: Action
    onSubmit: (action: Action) => void
}

const { Form, FormItem } = createForm<ICreateActionOption>()

interface ThinkingCheckboxProps {
    value?: boolean
    onChange?: (value: boolean) => void
}

function ThinkingCheckbox({ value, onChange }: ThinkingCheckboxProps) {
    const { t } = useTranslation()
    return (
        <Checkbox
            checked={value}
            onChange={(e) => {
                onChange?.((e.target as HTMLInputElement).checked)
            }}
        >
            <span style={{ fontSize: '13px' }}>{t('Enable')}</span>
        </Checkbox>
    )
}

interface ActionThinkingLevelSelectorProps {
    levels: ThinkingLevel[]
    defaultLevel: ThinkingLevel
    value?: ThinkingLevel
    onChange?: (value: ThinkingLevel) => void
}

function ActionThinkingLevelSelector({ levels, defaultLevel, value, onChange }: ActionThinkingLevelSelectorProps) {
    const { t } = useTranslation()
    const displayValue = clampThinkingLevel(value, { levels, defaultLevel })
    return (
        <Select
            size='compact'
            searchable={false}
            clearable={false}
            options={levels.map((level) => ({ id: level, label: formatThinkingLevelLabel(level, t) }))}
            value={[{ id: displayValue }]}
            onChange={(params) => {
                const next = params.value[0]?.id as ThinkingLevel | undefined
                if (next) {
                    onChange?.(next)
                }
            }}
        />
    )
}

function isManagedActionThinkingProvider(provider: Provider | undefined): provider is 'Claude' | 'Gemini' {
    return provider === 'Claude' || provider === 'Gemini'
}

function sanitizeActionInitialValues(
    action: Action | undefined,
    fallbackProvider: Provider
): ICreateActionOption | undefined {
    if (!action) {
        return undefined
    }
    const resolved = resolveActionThinking(action, action.provider || fallbackProvider)
    if (
        resolved.thinkingEnabled === undefined &&
        resolved.thinkingLevel === undefined &&
        (action.thinking !== undefined || action.thinkingLevel !== undefined)
    ) {
        const next: ICreateActionOption = { ...action }
        delete next.thinking
        delete next.thinkingLevel
        return next
    }
    return action
}

function hasEffectiveThinkingOverride(action: Action | undefined, fallbackProvider: Provider): boolean {
    if (!action) {
        return false
    }
    const resolved = resolveActionThinking(action, action.provider || fallbackProvider)
    return resolved.thinkingEnabled !== undefined || resolved.thinkingLevel !== undefined
}

export function ActionForm(props: IActionFormProps) {
    const { theme, themeType } = useTheme()
    const styles = useStyles({ theme, themeType })
    const { settings } = useSettings()

    const { t } = useTranslation()

    const [loading, setLoading] = useState(false)
    const [values, setValues] = useState<ICreateActionOption | undefined>(() =>
        sanitizeActionInitialValues(props.action, settings.provider)
    )
    const [overrideThinking, setOverrideThinking] = useState(() =>
        hasEffectiveThinkingOverride(props.action, settings.provider)
    )

    useEffect(() => {
        setValues(sanitizeActionInitialValues(props.action, settings.provider))
        setOverrideThinking(hasEffectiveThinkingOverride(props.action, settings.provider))
    }, [props.action, settings.provider])

    const resolveThinkingSpecForAction = useCallback(
        (provider: Provider, explicitActionModel: string | undefined) => {
            if (provider === 'Claude') {
                const effectiveModel =
                    explicitActionModel ||
                    (settings.claudeAPIModel === CUSTOM_MODEL_ID
                        ? settings.claudeCustomModelName ?? ''
                        : settings.claudeAPIModel ?? '')
                const claudeApiUrl = settings.claudeAPIURL?.trim() || 'https://api.anthropic.com'
                const cachedCaps = effectiveModel
                    ? getCachedModelCapabilitiesSync('Claude', claudeApiUrl, settings.claudeAPIKey, effectiveModel)
                    : undefined
                return resolveModelThinkingSpec('Claude', effectiveModel, cachedCaps)
            }
            if (provider === 'Gemini') {
                const effectiveModel = normalizeModelId(explicitActionModel || settings.geminiAPIModel || '')
                const geminiApiUrl = settings.geminiAPIURL?.trim() || defaultGeminiAPIURL
                const cachedCaps = effectiveModel
                    ? getCachedModelCapabilitiesSync('Gemini', geminiApiUrl, settings.geminiAPIKey, effectiveModel)
                    : undefined
                return resolveModelThinkingSpec('Gemini', effectiveModel, cachedCaps)
            }
            return undefined
        },
        [
            settings.claudeAPIKey,
            settings.claudeAPIModel,
            settings.claudeAPIURL,
            settings.claudeCustomModelName,
            settings.geminiAPIKey,
            settings.geminiAPIModel,
            settings.geminiAPIURL,
        ]
    )

    const effectiveProvider = values?.provider || settings.provider
    const explicitActionModel = values?.provider ? values.apiModel?.trim() || undefined : undefined
    const thinkingSpec = useMemo(
        () => resolveThinkingSpecForAction(effectiveProvider, explicitActionModel),
        [effectiveProvider, explicitActionModel, resolveThinkingSpecForAction]
    )

    const onSubmit = useCallback(
        async (submittedValues: ICreateActionOption) => {
            setLoading(true)
            const nextProvider = submittedValues.provider || undefined
            const nextEffectiveProvider = nextProvider || settings.provider
            const nextApiModel = nextProvider ? submittedValues.apiModel?.trim() || undefined : undefined
            const nextSpec = resolveThinkingSpecForAction(nextEffectiveProvider, nextApiModel)

            const applyOverride = Boolean(nextSpec?.supported && overrideThinking)
            const effectiveThinking = applyOverride ? Boolean(submittedValues.thinking) : undefined
            const effectiveLevel =
                applyOverride && effectiveThinking && nextSpec && nextSpec.levels.length > 1
                    ? clampThinkingLevel(submittedValues.thinkingLevel ?? values?.thinkingLevel, nextSpec)
                    : undefined

            let action: Action
            if (props.action) {
                const updatePayload: IUpdateActionOption = {
                    ...submittedValues,
                    provider: nextProvider ?? null,
                    apiModel: nextApiModel ?? null,
                    thinking: applyOverride ? Boolean(submittedValues.thinking) : null,
                    thinkingLevel: effectiveLevel ?? null,
                }
                action = await actionService.update(props.action, updatePayload)
            } else {
                const createPayload: ICreateActionOption = {
                    ...submittedValues,
                    provider: nextProvider,
                    apiModel: nextApiModel,
                    thinking: effectiveThinking,
                    thinkingLevel: effectiveLevel,
                }
                action = await actionService.create(createPayload)
            }
            props.onSubmit(action)
            setLoading(false)
        },
        [overrideThinking, props, resolveThinkingSpecForAction, settings.provider, values?.thinkingLevel]
    )

    const rolePlaceholdersCaption = (
        <ul className={styles.placeholderCaptionContainer}>
            <li>
                <span className={styles.placeholder}>{'${sourceLang}'}</span> {t('represents the source language')}
            </li>
            <li>
                <span className={styles.placeholder}>{'${targetLang}'}</span> {t('represents the target language')}
            </li>
        </ul>
    )

    const commandPlaceholdersCaption = (
        <ul className={styles.placeholderCaptionContainer}>
            <li>
                <span className={styles.placeholder}>{'${sourceLang}'}</span> {t('represents the source language')}
            </li>
            <li>
                <span className={styles.placeholder}>{'${targetLang}'}</span> {t('represents the target language')}
            </li>
            <li>
                <span className={styles.placeholder}>{'${text}'}</span>{' '}
                {t(
                    'represents the original text, which is usually not needed inside the prompt because it is automatically injected'
                )}
            </li>
        </ul>
    )

    const rolePromptCaption = (
        <div className={styles.promptCaptionContainer}>
            <div>{t('Role prompt indicates what role the action represents.')}</div>
            <div>{t('Role prompt example: You are a translator.')}</div>
            <div>{t('Placeholders')}:</div>
            <div>{rolePlaceholdersCaption}</div>
        </div>
    )

    const commandPromptCaption = (
        <div className={styles.promptCaptionContainer}>
            <div>
                {t(
                    'Command prompt indicates what command should be issued to the role represented by the action when the action is executed.'
                )}
            </div>
            <div>
                {t('Command prompt example: Please translate the following text from ${sourceLang} to ${targetLang}.')}
            </div>
            <div>{t('Placeholders')}:</div>
            <div>{commandPlaceholdersCaption}</div>
        </div>
    )

    const handleValuesChange = useCallback((_changes: Partial<ICreateActionOption>, values: ICreateActionOption) => {
        setValues(values)
    }, [])

    return (
        <Form initialValues={values} onValuesChange={handleValuesChange} onFinish={onSubmit}>
            {!props.action?.mode && (
                <>
                    <FormItem required name='name' label={t('Name')}>
                        <Input size='compact' />
                    </FormItem>
                    <FormItem required name='icon' label={t('Icon')}>
                        <IconPicker />
                    </FormItem>
                    <FormItem name='rolePrompt' label={`${t('Role Prompt')} (Optional)`} caption={rolePromptCaption}>
                        <Textarea
                            rows={4}
                            overrides={{
                                Root: {
                                    style: {
                                        width: '100%',
                                    },
                                },
                            }}
                            size='compact'
                            resize='vertical'
                        />
                    </FormItem>
                    <FormItem required name='commandPrompt' label={t('Command Prompt')} caption={commandPromptCaption}>
                        <Textarea
                            rows={4}
                            overrides={{
                                Root: {
                                    style: {
                                        width: '100%',
                                    },
                                },
                            }}
                            size='compact'
                            resize='vertical'
                        />
                    </FormItem>
                    <FormItem name='outputRenderingFormat' label={t('Output rendering format')}>
                        <RenderingFormatSelector />
                    </FormItem>
                </>
            )}
            <FormItem name='provider' label={`${t('Action Provider')} (Optional)`}>
                <ProviderSelector />
            </FormItem>
            {values?.provider && (
                <FormItem name='apiModel' label={`${t('Action Model')} (Optional)`}>
                    <Input
                        size='compact'
                        placeholder={
                            values.provider === 'Gemini'
                                ? 'e.g. gemini-3.5-flash-lite'
                                : values.provider === 'Claude'
                                ? 'e.g. claude-sonnet-4-20250514'
                                : t('Custom Model Name')
                        }
                    />
                </FormItem>
            )}
            {isManagedActionThinkingProvider(effectiveProvider) && thinkingSpec?.supported && (
                <>
                    <div style={{ marginBottom: 12 }}>
                        <Checkbox
                            checked={overrideThinking}
                            onChange={(e) => {
                                setOverrideThinking((e.target as HTMLInputElement).checked)
                            }}
                        >
                            <span style={{ fontSize: '13px' }}>{t('Override thinking settings')}</span>
                        </Checkbox>
                    </div>
                    {overrideThinking && (
                        <>
                            <FormItem
                                name='thinking'
                                label={t('Enable Thinking')}
                                caption={
                                    !thinkingSpec.canDisable && !values?.thinking
                                        ? t('This model always thinks; when disabled, the lowest effort level is used.')
                                        : undefined
                                }
                            >
                                <ThinkingCheckbox />
                            </FormItem>
                            {values?.thinking && thinkingSpec.levels.length > 1 && (
                                <FormItem name='thinkingLevel' label={t('Thinking Level')}>
                                    <ActionThinkingLevelSelector
                                        levels={thinkingSpec.levels}
                                        defaultLevel={thinkingSpec.defaultLevel}
                                    />
                                </FormItem>
                            )}
                        </>
                    )}
                </>
            )}
            <div
                style={{
                    display: 'flex',
                    alignItems: 'center',
                    flexDirection: 'row',
                    gap: 10,
                }}
            >
                <div
                    style={{
                        marginInlineEnd: 'auto',
                    }}
                />
                <Button isLoading={loading} size='compact'>
                    {t('Submit')}
                </Button>
            </div>
        </Form>
    )
}
