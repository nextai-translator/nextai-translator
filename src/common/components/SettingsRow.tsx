import { cloneElement, useId, type CSSProperties, type ReactElement, type ReactNode } from 'react'
import { useTheme } from '../hooks/useTheme'
import styles from './SettingsRow.module.css'

export function SettingsGroup({
    title,
    hidden,
    children,
}: {
    title?: ReactNode
    hidden?: boolean
    children: ReactNode
}) {
    const { theme } = useTheme()
    const id = useId()
    const palette = {
        '--settings-surface': theme.colors.backgroundPrimary,
        '--settings-border': theme.colors.borderOpaque,
        '--settings-text': theme.colors.contentPrimary,
        '--settings-secondary': theme.colors.contentSecondary,
        '--settings-error': theme.colors.contentNegative,
    } as CSSProperties

    return (
        <div
            className={styles.group}
            style={palette}
            hidden={hidden}
            role={title ? 'group' : undefined}
            aria-labelledby={title ? id : undefined}
        >
            {title && (
                <h3 id={id} className={styles.heading}>
                    {title}
                </h3>
            )}
            <div className={styles.card}>{children}</div>
        </div>
    )
}

interface SettingsRowProps {
    label: ReactNode
    caption?: ReactNode
    error?: string
    required?: boolean
    compact?: boolean
    wide?: boolean
    children: ReactElement
}

export function SettingsRow({ label, caption, error, required, compact, wide, children }: SettingsRowProps) {
    const id = useId()
    const Label = children.props.id ? 'label' : 'div'
    const description = caption ? id + '-description' : undefined
    const errorId = error ? id + '-error' : undefined
    const describedBy = [description, errorId].filter(Boolean).join(' ') || undefined

    return (
        <div className={styles.row} data-wide={wide || undefined}>
            <div className={styles.description}>
                <Label id={id} htmlFor={children.props.id} className={styles.label}>
                    {label}
                    {required && <span aria-hidden='true'> *</span>}
                </Label>
                {caption && (
                    <div id={description} className={styles.caption}>
                        {caption}
                    </div>
                )}
            </div>
            <div
                className={styles.control}
                data-compact={compact || undefined}
                role='group'
                aria-labelledby={id}
                aria-describedby={describedBy}
            >
                {cloneElement(children, {
                    'aria-labelledby':
                        children.props['aria-labelledby'] ?? (children.props['aria-label'] ? undefined : id),
                    'aria-describedby': describedBy ?? children.props['aria-describedby'],
                    ...(error && {
                        'error': typeof children.type === 'string' ? undefined : true,
                        'aria-invalid': true,
                        'aria-errormessage': errorId,
                    }),
                })}
                {error && (
                    <div className={styles.error} id={errorId} role='alert'>
                        {error}
                    </div>
                )}
            </div>
        </div>
    )
}
