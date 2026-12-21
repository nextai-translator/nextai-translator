import { useId, type AriaAttributes, type ReactNode } from 'react'
import { createUseStyles } from 'react-jss'
import { useTheme } from '../hooks/useTheme'
import type { IThemedStyleProps } from '../types'

const useStyles = createUseStyles({
    group: ({ theme }: IThemedStyleProps) => ({
        display: 'flex',
        width: 'fit-content',
        flexWrap: 'wrap',
        maxWidth: '100%',
        marginInlineStart: 'auto',
        gap: '2px',
        padding: '2px',
        boxSizing: 'border-box',
        borderRadius: '9px',
        background: theme.colors.backgroundTertiary,
    }),
    segment: ({ theme, themeType }: IThemedStyleProps) => ({
        'position': 'relative',
        'flex': '1 0 auto',
        'minWidth': 0,
        'maxWidth': '100%',
        '& input': {
            position: 'absolute',
            opacity: 0,
            width: '1px',
            height: '1px',
        },
        '& span': {
            display: 'grid',
            placeItems: 'center',
            textAlign: 'center',
            overflowWrap: 'anywhere',
            height: '100%',
            minHeight: 'calc(var(--settings-control-size, 30px) - 4px)',
            boxSizing: 'border-box',
            padding: '3px 6px',
            borderRadius: '7px',
            fontSize: 'var(--settings-control-font-size, 0.95em)',
            lineHeight: 'var(--settings-control-line-height, 1.25)',
            color: theme.colors.contentSecondary,
            cursor: 'pointer',
        },
        '& input:enabled + span:hover': {
            color: theme.colors.contentPrimary,
        },
        '& input:checked + span': {
            // Lighter than the track in dark mode, as in light mode.
            background: themeType === 'dark' ? 'rgba(255, 255, 255, 0.16)' : theme.colors.backgroundPrimary,
            color: theme.colors.contentPrimary,
            boxShadow: '0 1px 3px rgba(0, 0, 0, 0.22)',
        },
        '& input:focus-visible + span': {
            outline: '2px solid currentColor',
            outlineOffset: '-2px',
        },
        '& input:disabled + span': {
            opacity: 0.65,
            cursor: 'default',
        },
    }),
})

interface Props<Value> extends AriaAttributes {
    options: readonly { id: Value; label: ReactNode; title?: string }[]
    value: Value | undefined
    onChange?: (value: Value) => void
    onBlur?: () => void
    disabled?: boolean
}

export function SegmentedControl<Value extends string | number | undefined>({
    options,
    value,
    onChange,
    onBlur,
    disabled,
    ...aria
}: Props<Value>) {
    const name = useId()
    const styles = useStyles(useTheme())

    return (
        <div
            role='radiogroup'
            {...aria}
            className={styles.group}
            onBlur={(event) => {
                if (!event.currentTarget.contains(event.relatedTarget)) onBlur?.()
            }}
        >
            {options.map(({ id, label, title }) => (
                <label key={id ?? 'off'} title={title} className={styles.segment}>
                    <input
                        type='radio'
                        name={name}
                        checked={value === id}
                        onChange={() => onChange?.(id)}
                        disabled={disabled}
                    />
                    <span>{label}</span>
                </label>
            ))}
        </div>
    )
}
