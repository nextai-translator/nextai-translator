/* eslint-disable @typescript-eslint/no-explicit-any */
import { WebviewWindow } from '@tauri-apps/api/webviewWindow'
import type { UnlistenFn } from '@tauri-apps/api/event'
import { PhysicalPosition, PhysicalSize, currentMonitor } from '@tauri-apps/api/window'
import { useEffect } from 'react'

const POSITION_KEY_SUFFIX = '_position'
const SIZE_KEY_SUFFIX = '_size'

export type WindowMemoProps = {
    size: boolean
    position: boolean
    show: boolean
}

/**
 * memorized window props
 */
export const useMemoWindow = (props: WindowMemoProps) => {
    useEffect(() => {
        const appWindow = WebviewWindow.getCurrent()
        const label = appWindow.label ?? 'main'
        const positionKey = `${label}${POSITION_KEY_SUFFIX}`
        const sizeKey = `${label}${SIZE_KEY_SUFFIX}`
        const initWindow = async () => {
            try {
                if (props.position) {
                    const storagePosition = localStorage.getItem(positionKey)
                    if (storagePosition) {
                        const { x, y } = JSON.parse(storagePosition)
                        if (x < 0 || y < 0) {
                            await appWindow.center()
                        } else {
                            await appWindow.setPosition(new PhysicalPosition(x, y))
                        }
                    } else {
                        await appWindow.center()
                    }
                } else {
                    localStorage.removeItem(positionKey)
                }
                if (props.size) {
                    const storageSize = localStorage.getItem(sizeKey)
                    if (storageSize) {
                        let { height, width } = JSON.parse(storageSize)
                        // The saved size is in physical pixels; floor it at the window's minimum
                        // size (540x400) rather than at a fixed 600x800, which grew every smaller
                        // window back each time the app started (#1986).
                        const scale = await appWindow.scaleFactor()
                        height = Math.max(height, Math.round(400 * scale))
                        width = Math.max(width, Math.round(540 * scale))
                        // Never taller or wider than the screen's work area: an edge under the
                        // taskbar or off the screen cannot be dragged (#1984).
                        const monitor = await currentMonitor()
                        if (monitor) {
                            const [outer, inner] = await Promise.all([appWindow.outerSize(), appWindow.innerSize()])
                            const { width: areaWidth, height: areaHeight } = monitor.workArea.size
                            width = Math.min(width, areaWidth - (outer.width - inner.width))
                            height = Math.min(height, areaHeight - (outer.height - inner.height))
                        }
                        await appWindow.setSize(new PhysicalSize(width, height))
                        if (monitor) {
                            // A window grown at the bottom or right edge would hang off the screen.
                            const [position, outer] = await Promise.all([
                                appWindow.outerPosition(),
                                appWindow.outerSize(),
                            ])
                            const area = monitor.workArea
                            const right = area.position.x + area.size.width
                            const bottom = area.position.y + area.size.height
                            const x = Math.max(area.position.x, Math.min(position.x, right - outer.width))
                            const y = Math.max(area.position.y, Math.min(position.y, bottom - outer.height))
                            if (x !== position.x || y !== position.y) {
                                await appWindow.setPosition(new PhysicalPosition(x, y))
                            }
                        }
                    }
                } else {
                    localStorage.removeItem(sizeKey)
                }
            } catch (e) {
                console.error(e)
            } finally {
                if (props.show) {
                    await appWindow.unminimize()
                    await appWindow.setFocus()
                    await appWindow.show()
                }
            }
        }
        void initWindow()
    }, [props.position, props.size, props.show])

    useEffect(() => {
        const appWindow = WebviewWindow.getCurrent()
        const label = appWindow.label ?? 'main'
        const positionKey = `${label}${POSITION_KEY_SUFFIX}`
        const sizeKey = `${label}${SIZE_KEY_SUFFIX}`
        let unListenMove: UnlistenFn | undefined
        let unListenResize: UnlistenFn | undefined

        if (props.position) {
            appWindow
                .onMoved(({ payload }) => {
                    localStorage.setItem(positionKey, JSON.stringify(payload))
                })
                .then((unListen: UnlistenFn) => {
                    unListenMove = unListen
                })
        }
        if (props.size) {
            appWindow
                .onResized(async ({ payload }) => {
                    // A minimized window reports a tiny size on Windows.
                    if (await appWindow.isMinimized()) {
                        return
                    }
                    localStorage.setItem(sizeKey, JSON.stringify(payload))
                })
                .then((unListen: UnlistenFn) => {
                    unListenResize = unListen
                })
        }

        return () => {
            unListenMove?.()
            unListenResize?.()
        }
    }, [props.position, props.size])
}
