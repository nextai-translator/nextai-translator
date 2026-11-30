import { computePosition, shift, flip, offset, type ReferenceElement, size } from '@floating-ui/dom'
import { PropsWithChildren, useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import Draggable, { DraggableData, DraggableEvent } from 'react-draggable'
import {
    documentPadding,
    dragRegionSelector,
    popupCardInnerContainerId,
    popupCardMaxWidth,
    popupCardMinHeight,
    popupCardMinHeightAfterTranslation,
    popupCardMinWidth,
    popupCardOffset,
    zIndex,
} from './consts'
import { createUseStyles } from 'react-jss'

type Props = {
    reference: ReferenceElement
    compact?: boolean
} & PropsWithChildren

const useStyles = createUseStyles({
    container: {
        position: 'fixed',
        zIndex,
        borderRadius: '14px',
        boxShadow: '0 2px 8px rgba(0,0,0,0.08), 0 8px 24px rgba(0,0,0,0.12), 0 0 0 1px rgba(0,0,0,0.04)',
        minWidth: `${popupCardMinWidth}px`,
        maxWidth: `${popupCardMaxWidth}px`,
        lineHeight: '1.6',
        fontSize: '13px',
        color: '#333',
        font: '14px/1.6 "Inter",-apple-system,BlinkMacSystemFont,Segoe UI,Roboto,Helvetica Neue,Arial,sans-serif,Apple Color Emoji,Segoe UI Emoji,Segoe UI Symbol,Noto Color Emoji',
        letterSpacing: '-0.01em',
        minHeight: `${popupCardMinHeight}px`,
        width: 'max-content',
        overflow: 'hidden',
        resize: 'both',
    },
})

export default function InnerContainer({ children, reference, compact }: Props) {
    const styles = useStyles()

    const draggedRef = useRef(false)
    const draggableRef = useRef<HTMLDivElement | null>(null)
    const [position, setPosition] = useState({ x: 0, y: 0 })

    const updatePosition = useCallback(async () => {
        if (!draggableRef.current) {
            return
        }
        const { x, y } = await computePosition(reference, draggableRef.current, {
            placement: 'bottom',
            middleware: [
                shift({ padding: documentPadding }),
                offset(popupCardOffset),
                flip(),
                size({
                    apply({ availableHeight, elements }) {
                        Object.assign(elements.floating.style, {
                            maxHeight: `${Math.max(popupCardMinHeightAfterTranslation, availableHeight)}px`,
                            overflow: 'hidden',
                        })
                    },
                }),
            ],
            strategy: 'fixed',
        })

        if (!draggableRef.current || draggedRef.current) {
            return
        }
        Object.assign(draggableRef.current.style, {
            left: `${Math.max(documentPadding, x)}px`,
            top: `${Math.max(documentPadding, y)}px`,
        })
    }, [reference])

    function handleResizeStart(event: MouseEvent) {
        if (!draggableRef.current || event.target !== draggableRef.current) {
            return
        }
        draggedRef.current = true
        draggableRef.current.style.maxWidth = `calc(100vw - ${documentPadding * 2}px)`
    }

    function handleOnDrag(event: DraggableEvent, data: DraggableData) {
        draggedRef.current = true
        setPosition({ x: data.x, y: data.y })
    }

    useEffect(() => {
        if (!draggableRef.current) {
            return
        }
        const resizeObserver = new ResizeObserver(() => {
            if (draggedRef.current) {
                // do nothing if has been dragged
            } else {
                updatePosition()
            }
        })
        resizeObserver.observe(draggableRef.current)
        return () => {
            resizeObserver.disconnect()
        }
    }, [reference, updatePosition])

    useLayoutEffect(() => {
        if (compact || !draggedRef.current || !draggableRef.current) {
            return
        }
        // The full card can be larger than the compact card at the same position.
        const { left, top, width, height } = draggableRef.current.getBoundingClientRect()
        const x = Math.max(documentPadding, Math.min(left, window.innerWidth - width - documentPadding))
        const y = Math.max(documentPadding, Math.min(top, window.innerHeight - height - documentPadding))
        setPosition((current) => ({ x: current.x + x - left, y: current.y + y - top }))
    }, [compact])

    return (
        <Draggable
            nodeRef={draggableRef}
            handle={dragRegionSelector}
            cancel='button'
            bounds='html'
            position={position}
            onDrag={handleOnDrag}
            onMouseDown={handleResizeStart}
        >
            <div
                ref={draggableRef}
                className={styles.container}
                id={popupCardInnerContainerId}
                style={compact ? { minWidth: 'auto', minHeight: 'auto', resize: 'none' } : undefined}
            >
                {children}
            </div>
        </Draggable>
    )
}
