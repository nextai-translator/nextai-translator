import { forwardRef, useImperativeHandle, useRef } from 'react'
import { createUseStyles } from 'react-jss'
import { IThemedStyleProps } from '../types'
import { useTheme } from '../hooks/useTheme'
import { getAssetUrl } from '../utils'
import icon from '@/common/assets/images/icon.png'
import { Tooltip } from './Tooltip'

const useStyles = createUseStyles({
    iconContainer: {
        display: 'flex',
        alignItems: 'center',
        gap: '8px',
        flexShrink: 0,
        marginRight: 'auto',
    },
    icon: {
        'display': 'block',
        'width': '16px',
        'height': '16px',
        '-ms-user-select': 'none',
        '-webkit-user-select': 'none',
        'user-select': 'none',
        'pointerEvents': 'none',
    },
    iconButton: ({ theme }: IThemedStyleProps) => ({
        'display': 'flex',
        'alignItems': 'center',
        'justifyContent': 'center',
        'background': 'transparent',
        'border': 0,
        'borderRadius': '4px',
        'cursor': 'pointer',
        'padding': '2px',
        '&:hover': {
            background: theme.colors.backgroundSecondary,
        },
    }),
    iconText: (props: IThemedStyleProps) => ({
        color: props.themeType === 'dark' ? props.theme.colors.contentSecondary : props.theme.colors.contentPrimary,
        fontSize: '12px',
        fontWeight: 600,
        letterSpacing: '0.01em',
        cursor: 'unset',
        userSelect: 'none',
    }),
})

export type LogoWithTextRef = {
    hideText: () => void
    showText: () => void
}

interface LogoWithTextProps {
    iconAction?: {
        label: string
        onClick: () => void
    }
}

const LogoWithText = forwardRef<LogoWithTextRef, LogoWithTextProps>(function LogoWithText({ iconAction }, ref) {
    const { theme, themeType } = useTheme()
    const styles = useStyles({ theme, themeType })

    const logoTextRef = useRef<HTMLDivElement>(null)

    useImperativeHandle(
        ref,
        () => {
            return {
                hideText() {
                    if (logoTextRef.current) {
                        logoTextRef.current.style.display = 'none'
                    }
                },
                showText() {
                    if (logoTextRef.current) {
                        logoTextRef.current.style.display = 'flex'
                    }
                },
            }
        },
        []
    )

    const logo = <img className={styles.icon} src={getAssetUrl(icon)} alt='' />
    return (
        <div data-tauri-drag-region className={styles.iconContainer}>
            {iconAction ? (
                <Tooltip content={iconAction.label} placement='bottomLeft' onMouseEnterDelay={300}>
                    <button
                        type='button'
                        className={styles.iconButton}
                        onClick={iconAction.onClick}
                        aria-label={iconAction.label}
                    >
                        {logo}
                    </button>
                </Tooltip>
            ) : (
                logo
            )}
            <div data-tauri-drag-region className={styles.iconText} ref={logoTextRef}>
                NextAI Translator
            </div>
        </div>
    )
})

export default LogoWithText
