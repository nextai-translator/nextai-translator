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
import { ThinkingLevel } from '../engines/interfaces'
import { getCachedModelCapabilitiesSync } from '../engines/model-cache'
import { clampThinkingLevel, formatThinkingLevelLabel, resolveModelThinkingSpec } from '../engines/model-capabilities'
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

export function ActionForm(props: IActionFormProps) {
    const { theme, themeType } = useTheme()
    const styles = useStyles({ theme, themeType })
    const { settings } = useSettings()

    const { t } = useTranslation()

    const [loading, setLoading] = useState(false)
    const [values, setValues] = useState<ICreateActionOption | undefined>(props.action)
    const [overrideThinking, setOverrideThinking] = useState(
        Boolean(props.action && (props.action.thinking !== undefined || props.action.thinkingLevel !== undefined))
    )

    useEffect(() => {
        setValues(props.action)
        setOverrideThinking(
            Boolean(props.action && (props.action.thinking !== undefined || props.action.thinkingLevel !== undefined))
        )
    }, [props.action])

    const effectiveProvider = values?.provider || settings.provider
    const effectiveClaudeModel =
        (values?.provider ? values.apiModel?.trim() : '') ||
        (settings.claudeAPIModel === CUSTOM_MODEL_ID
            ? settings.claudeCustomModelName ?? ''
            : settings.claudeAPIModel ?? '')
    const claudeThinkingSpec = useMemo(() => {
        if (effectiveProvider !== 'Claude') {
            return undefined
        }
        const cachedCaps = effectiveClaudeModel
            ? getCachedModelCapabilitiesSync(
                  'Claude',
                  settings.claudeAPIURL,
                  settings.claudeAPIKey,
                  effectiveClaudeModel
              )
            : undefined
        return resolveModelThinkingSpec('Claude', effectiveClaudeModel, cachedCaps)
    }, [effectiveClaudeModel, effectiveProvider, settings.claudeAPIKey, settings.claudeAPIURL])

    const onSubmit = useCallback(
        async (submittedValues: ICreateActionOption) => {
            setLoading(true)
            const nextProvider = submittedValues.provider || undefined
            const nextEffectiveProvider = nextProvider || settings.provider
            const nextApiModel = nextProvider ? submittedValues.apiModel?.trim() || undefined : undefined
            const nextClaudeModel =
                nextApiModel ||
                (settings.claudeAPIModel === CUSTOM_MODEL_ID
                    ? settings.claudeCustomModelName ?? ''
                    : settings.claudeAPIModel ?? '')
            const nextSpec =
                nextEffectiveProvider === 'Claude'
                    ? resolveModelThinkingSpec(
                          'Claude',
                          nextClaudeModel,
                          nextClaudeModel
                              ? getCachedModelCapabilitiesSync(
                                    'Claude',
                                    settings.claudeAPIURL,
                                    settings.claudeAPIKey,
                                    nextClaudeModel
                                )
                              : undefined
                      )
                    : undefined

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
        [
            overrideThinking,
            props,
            settings.claudeAPIKey,
            settings.claudeAPIModel,
            settings.claudeAPIURL,
            settings.claudeCustomModelName,
            settings.provider,
            values?.thinkingLevel,
        ]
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
                    <Input size='compact' placeholder='e.g. claude-sonnet-4-20250514' />
                </FormItem>
            )}
            {effectiveProvider === 'Claude' && claudeThinkingSpec?.supported && (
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
                                    !claudeThinkingSpec.canDisable && !values?.thinking
                                        ? t('This model always thinks; when disabled, the lowest effort level is used.')
                                        : undefined
                                }
                            >
                                <ThinkingCheckbox />
                            </FormItem>
                            {values?.thinking && claudeThinkingSpec.levels.length > 1 && (
                                <FormItem name='thinkingLevel' label={t('Thinking Level')}>
                                    <ActionThinkingLevelSelector
                                        levels={claudeThinkingSpec.levels}
                                        defaultLevel={claudeThinkingSpec.defaultLevel}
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
