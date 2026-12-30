import { IconBaseProps } from 'react-icons'
import ColorLogo from '@/common/assets/images/xindu.svg?react'
import MonoLogo from '@/common/assets/images/xindu-mono.svg?react'
import { useTheme } from '@/common/hooks/useTheme'

export function XinduIcon({ size }: IconBaseProps) {
    const { themeType } = useTheme()
    const Logo = themeType === 'dark' ? MonoLogo : ColorLogo
    return <Logo width={size} height={size} aria-hidden='true' />
}
