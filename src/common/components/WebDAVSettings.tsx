import { useEffect, useId, useRef, useState } from 'react'
import { Button } from 'baseui-sd/button'
import { FormControl } from 'baseui-sd/form-control'
import { Input } from 'baseui-sd/input'
import { createUseStyles } from 'react-jss'
import { useTranslation } from 'react-i18next'
import { useLiveQuery } from 'dexie-react-hooks'
import { getBrowser, isTauri } from '../utils'
import { useTheme } from '../hooks/useTheme'
import type { IThemedStyleProps } from '../types'
import {
    type ConflictPreference,
    type SettingsChanges,
    type WebDAVConnection,
    MIN_PASSPHRASE_LENGTH,
    SyncConflict,
    SyncError,
    validateWebDAVConnection,
} from '../webdav-sync'
import {
    type WebDAVInterval,
    getWebDAVState,
    nextWebDAVRun,
    readLegacyWebDAVState,
    saveWebDAVState,
    syncWebDAV,
    webdavOrigin,
    WEBDAV_ALARM,
    WEBDAV_INTERVALS,
    withWebDAVLock,
} from '../webdav-schedule'

const useStyles = createUseStyles({
    intervals: ({ theme }: IThemedStyleProps) => ({
        display: 'inline-flex',
        flexWrap: 'wrap',
        gap: '3px',
        padding: '3px',
        maxWidth: '100%',
        boxSizing: 'border-box',
        borderRadius: '12px',
        background: theme.colors.backgroundTertiary,
    }),
    interval: ({ theme }: IThemedStyleProps) => ({
        'position': 'relative',
        'flex': '1 0 auto',
        '& input': {
            position: 'absolute',
            opacity: 0,
            width: '1px',
            height: '1px',
        },
        '& span': {
            display: 'block',
            textAlign: 'center',
            whiteSpace: 'nowrap',
            padding: '7px 12px',
            borderRadius: '9px',
            color: theme.colors.contentSecondary,
            cursor: 'pointer',
        },
        '& input:enabled + span:hover': {
            color: theme.colors.contentPrimary,
        },
        '& input:checked + span': {
            background: theme.colors.backgroundPrimary,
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

const emptyConnection: WebDAVConnection = { url: '', username: '', password: '', passphrase: '' }

interface Props {
    disabled: boolean
    applySettings: (settings: SettingsChanges) => Promise<void>
}

export function WebDAVSettings({ disabled, applySettings }: Props) {
    const { t } = useTranslation()
    const styles = useStyles(useTheme())
    const intervalGroup = useId()
    const saved = useLiveQuery(async () => (await getWebDAVState()) ?? readLegacyWebDAVState() ?? null)
    const [draft, setDraft] = useState<Partial<WebDAVConnection>>({})
    const [loading, setLoading] = useState(false)
    const [enableInterval, setEnableInterval] = useState<WebDAVInterval>()
    const [message, setMessage] = useState<SyncError | SyncConflict | 'synced'>()
    const [permissions, setPermissions] = useState<typeof import('webextension-polyfill')['permissions']>()
    const running = useRef(false)
    const desktop = isTauri()
    const schedule = saved?.schedule
    const intervalOptions = [undefined, ...WEBDAV_INTERVALS]
    const connection = {
        ...emptyConnection,
        url: saved?.url ?? '',
        username: saved?.username ?? '',
        ...(schedule ? { password: schedule.password, passphrase: schedule.passphrase } : draft),
    }

    useEffect(() => {
        if (!desktop) {
            // Resolve the module before the click so the permission prompt can use the browser's user gesture.
            import('webextension-polyfill').then(({ default: browser }) => setPermissions(() => browser.permissions))
        }
    }, [desktop])

    const run = async (operation: () => Promise<void>) => {
        if (running.current) return
        running.current = true
        setLoading(true)
        setMessage(undefined)
        try {
            await operation()
        } catch (error) {
            setMessage(error instanceof SyncError || error instanceof SyncConflict ? error : new SyncError('storage'))
        } finally {
            running.current = false
            setLoading(false)
        }
    }

    const updateAlarm = async (minutes?: WebDAVInterval) => {
        if (desktop) return
        const { default: browser } = await import('webextension-polyfill')
        if (minutes) {
            browser.alarms.create(WEBDAV_ALARM, { periodInMinutes: minutes })
        } else {
            await browser.alarms.clear(WEBDAV_ALARM)
        }
    }

    const sync = (preference?: ConflictPreference, minutes?: WebDAVInterval) =>
        run(async () => {
            setEnableInterval(minutes)
            const url = validateWebDAVConnection(connection)
            const origins = [webdavOrigin(url)]
            if (!desktop && !(await permissions?.request({ origins }).catch(() => false))) {
                throw new SyncError('permission')
            }
            const resolution =
                preference && message instanceof SyncConflict ? { preference, snapshot: message.snapshot } : undefined
            await withWebDAVLock(async () => {
                const current = (await getWebDAVState()) ?? readLegacyWebDAVState()
                const active = current?.schedule
                if (
                    active &&
                    (current.url !== url.href ||
                        current.username !== connection.username ||
                        active.password !== connection.password ||
                        active.passphrase !== connection.passphrase)
                ) {
                    throw new SyncError('local-changed')
                }
                const platform = desktop
                    ? (await import('../../tauri/webdav')).desktopWebDAV
                    : { storage: (await getBrowser()).storage.sync, fetch: window.fetch.bind(window) }
                const baseline = await syncWebDAV(platform, connection, current, resolution, applySettings)
                const nextSchedule = minutes
                    ? {
                          interval: minutes,
                          password: connection.password,
                          passphrase: connection.passphrase,
                          nextRunAt: nextWebDAVRun(minutes),
                      }
                    : active
                if (minutes) await updateAlarm(minutes)
                await saveWebDAVState({
                    url: url.href,
                    username: connection.username,
                    baseline,
                    schedule: nextSchedule,
                    lastSuccess: Date.now(),
                })
                setDraft(minutes || active ? {} : { password: connection.password, passphrase: connection.passphrase })
                setMessage('synced')
            })
        })

    const changeSchedule = (minutes?: WebDAVInterval) =>
        run(() =>
            withWebDAVLock(async () => {
                const current = await getWebDAVState()
                if (!current?.schedule) return
                const nextSchedule = minutes
                    ? { ...current.schedule, interval: minutes, nextRunAt: nextWebDAVRun(minutes) }
                    : undefined
                if (minutes) await updateAlarm(minutes)
                await saveWebDAVState({
                    ...current,
                    schedule: nextSchedule,
                    failure: minutes ? current.failure : undefined,
                })
                if (!minutes) await updateAlarm()
                setDraft({})
            })
        )

    const edit = (field: keyof WebDAVConnection, value: string) => {
        setMessage(undefined)
        setDraft((previous) => ({ ...previous, [field]: value }))
    }

    const failure = message instanceof SyncError ? message : saved?.failure
    const inputsDisabled = loading || saved === undefined || Boolean(schedule)
    const syncDisabled = disabled || saved === undefined || (!desktop && !permissions)

    const messages: Record<string, string> = {
        'url': t('Enter an HTTPS WebDAV directory URL.'),
        'credentials': t('Enter valid WebDAV credentials.'),
        'passphrase': t('Use an encryption passphrase of at least {{length}} characters.', {
            length: MIN_PASSPHRASE_LENGTH,
        }),
        'permission': t('Allow access to this WebDAV host to sync settings.'),
        'conflict': t(
            'Some settings changed on both devices. Choose which values to keep for the conflicting settings.'
        ),
        'conflict-changed': t('Settings changed after the conflict was shown. Sync again to review the new conflicts.'),
        'unauthorized': t('WebDAV rejected the credentials. Check the username and app password.'),
        'missing-folder': t('Use a WebDAV directory that exists and allows writing, then sync again.'),
        'create-folder': t('Could not create the app folder on WebDAV (HTTP {{status}}).', {
            status: failure?.status,
        }),
        'etag': t('This WebDAV server must return a strong ETag to update an existing settings file.'),
        'file': t('Unable to read the settings file. Verify the encryption passphrase and file format.'),
        'http': t('WebDAV returned HTTP {{status}}.', {
            status: failure?.status,
        }),
        'network': t('Unable to reach the WebDAV file. Check the URL and connection.'),
        'timeout': t('The WebDAV request timed out.'),
        'remote-changed': t('The WebDAV file changed during sync. Sync again to load the latest version.'),
        'local-changed': t('Local settings changed during sync. Sync again to include the latest changes.'),
        'size': t('The WebDAV settings file exceeds the size limit.'),
        'storage': t('Unable to save synced settings on this device.'),
    }
    const conflict = message instanceof SyncConflict ? message : undefined
    return (
        <section aria-label={t('WebDAV Sync')}>
            <FormControl label={t('WebDAV URL')}>
                <Input
                    id='webdav-url'
                    type='url'
                    value={connection.url}
                    placeholder='https://dav.jianguoyun.com/dav/'
                    onChange={(event) => edit('url', event.currentTarget.value)}
                    disabled={inputsDisabled}
                />
            </FormControl>
            <FormControl label={t('Username')}>
                <Input
                    id='webdav-username'
                    value={connection.username}
                    onChange={(event) => edit('username', event.currentTarget.value)}
                    disabled={inputsDisabled}
                />
            </FormControl>
            <FormControl label={t('Password')}>
                <Input
                    id='webdav-password'
                    type='password'
                    value={connection.password}
                    onChange={(event) => edit('password', event.currentTarget.value)}
                    disabled={inputsDisabled}
                />
            </FormControl>
            <FormControl
                label={t('Encryption passphrase')}
                caption={t(
                    'Use the same passphrase of at least {{length}} characters on each device to protect API keys and settings.',
                    {
                        length: MIN_PASSPHRASE_LENGTH,
                    }
                )}
            >
                <Input
                    id='webdav-passphrase'
                    type='password'
                    value={connection.passphrase}
                    onChange={(event) => edit('passphrase', event.currentTarget.value)}
                    disabled={inputsDisabled}
                />
            </FormControl>
            <Button
                type='button'
                size='compact'
                isLoading={loading}
                disabled={syncDisabled || loading}
                onClick={() => void sync()}
            >
                {t('Sync now')}
            </Button>
            {navigator.locks && (
                <div style={{ marginTop: '20px' }}>
                    <FormControl
                        label={t('Automatic sync interval')}
                        caption={t(
                            'Automatic sync stores your WebDAV password and encryption passphrase in this device’s app or browser profile.'
                        )}
                    >
                        <div
                            role='radiogroup'
                            aria-label={t('Automatic sync interval')}
                            aria-busy={loading}
                            className={styles.intervals}
                        >
                            {intervalOptions.map((minutes) => (
                                <label key={minutes ?? 'off'} className={styles.interval}>
                                    <input
                                        type='radio'
                                        name={intervalGroup}
                                        checked={minutes === schedule?.interval}
                                        disabled={loading || saved === undefined || (!schedule && syncDisabled)}
                                        onChange={() =>
                                            void (schedule ? changeSchedule(minutes) : sync(undefined, minutes))
                                        }
                                    />
                                    <span>
                                        {minutes === undefined
                                            ? t('Off')
                                            : minutes === 60
                                            ? t('1 hour')
                                            : t('{{minutes}} min', { minutes })}
                                    </span>
                                </label>
                            ))}
                        </div>
                    </FormControl>
                    {schedule && saved?.lastSuccess && (
                        <p>
                            {t('Last successful sync: {{time}}', {
                                time: new Date(saved.lastSuccess).toLocaleString(),
                            })}
                        </p>
                    )}
                </div>
            )}
            {disabled && <p>{t('Save your settings before syncing.')}</p>}
            <p role='status'>
                {conflict
                    ? messages.conflict
                    : failure?.code === 'conflict'
                    ? t('Automatic sync found a conflict. Select Sync now to review it.')
                    : failure
                    ? messages[failure.code]
                    : !schedule && message === 'synced' && t('Settings synced.')}
            </p>
            {conflict && (
                <>
                    <ul>
                        {conflict.items.map(({ key, action }) => (
                            <li key={key}>
                                {action
                                    ? t('Action: {{name}} ({{key}})', {
                                          name: action,
                                          key: key.slice('action:'.length),
                                      })
                                    : key}
                            </li>
                        ))}
                    </ul>
                    <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
                        <Button
                            type='button'
                            size='compact'
                            disabled={disabled || loading}
                            onClick={() => void sync('local', enableInterval)}
                        >
                            {t('Keep local changes')}
                        </Button>
                        <Button
                            type='button'
                            size='compact'
                            disabled={disabled || loading}
                            onClick={() => void sync('remote', enableInterval)}
                        >
                            {t('Keep WebDAV changes')}
                        </Button>
                    </div>
                </>
            )}
        </section>
    )
}
