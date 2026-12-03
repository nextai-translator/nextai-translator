import { IconBaseProps } from 'react-icons'
import Logo from '@/common/assets/images/morse.svg?react'
import { createUseStyles } from 'react-jss'

const useStyles = createUseStyles({
    icon: {
        '& path': {
            fill: 'currentColor',
        },
    },
})

export function MorseIcon(props: IconBaseProps) {
    const styles = useStyles()
    return <Logo aria-label='Morse' className={styles.icon} width={props.size} height={props.size} />
}
