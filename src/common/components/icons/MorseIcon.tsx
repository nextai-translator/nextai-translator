import { IconBaseProps } from 'react-icons'
import Logo from '@/common/assets/images/morse.svg?react'

// Morse's mark is a two-tone star, so we keep its own colours instead of
// filling it with currentColor.
export function MorseIcon(props: IconBaseProps) {
    return <Logo aria-label='Morse' width={props.size} height={props.size} />
}
