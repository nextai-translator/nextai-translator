import browser from 'webextension-polyfill'
import { getWebDAVState, runScheduledWebDAV, WEBDAV_ALARM, withWebDAVLock } from '../../common/webdav-schedule'

async function restoreAlarm() {
    await withWebDAVLock(async () => {
        const saved = await getWebDAVState()
        const alarm = await browser.alarms.get(WEBDAV_ALARM)
        if (!saved?.schedule) {
            if (alarm) await browser.alarms.clear(WEBDAV_ALARM)
        } else if (alarm?.periodInMinutes !== saved.schedule.interval) {
            browser.alarms.create(WEBDAV_ALARM, { periodInMinutes: saved.schedule.interval })
        }
    })
}

function ensureAlarm() {
    void restoreAlarm().catch(() => console.warn('Could not restore the WebDAV sync alarm.'))
}

browser.alarms.onAlarm.addListener((alarm) => {
    if (alarm.name === WEBDAV_ALARM) {
        void runScheduledWebDAV({
            storage: browser.storage.sync,
            fetch: globalThis.fetch.bind(globalThis),
            checkPermission: (origin) => browser.permissions.contains({ origins: [origin] }),
        }).catch(() => console.warn('Could not store the WebDAV sync result.'))
    }
})
browser.runtime.onStartup.addListener(ensureAlarm)
ensureAlarm()
