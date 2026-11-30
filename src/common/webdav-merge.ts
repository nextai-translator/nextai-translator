import { isEqual } from 'underscore'
import { isSettingValue, settingKeys } from './settings-schema'
import {
    defaultActionSettings,
    isActionSettings,
    type ActionSettingsSnapshot,
    type SyncedAction,
} from './webdav-action-settings'
import type { ISettings } from './types'

// Add new settings here only after checking that they can safely be applied on another device.
export const webdavSettingKeys = [
    'automaticCheckForUpdates',
    'apiKeys',
    'apiURL',
    'apiURLPath',
    'apiModel',
    'provider',
    'chatgptModel',
    'azureAPIKeys',
    'azureAPIURL',
    'azureAPIURLPath',
    'azureAPIModel',
    'azMaxWords',
    'miniMaxGroupID',
    'miniMaxAPIKey',
    'miniMaxAPIModel',
    'miniMaxAPIURL',
    'moonshotAPIKey',
    'moonshotAPIModel',
    'geminiAPIURL',
    'geminiAPIKey',
    'geminiAPIModel',
    'autoTranslate',
    'defaultTargetLanguage',
    'writingTargetLanguage',
    'themeType',
    'i18n',
    'selectInputElementsText',
    'readSelectedWordsFromInputElementsText',
    'disableCollectingStatistics',
    'autoCollect',
    'languageDetectionEngine',
    'customModelName',
    'thinkingEnabled',
    'groqAPIURL',
    'groqAPIURLPath',
    'groqAPIModel',
    'groqAPIKey',
    'groqCustomModelName',
    'claudeAPIURL',
    'claudeAPIURLPath',
    'claudeAPIModel',
    'claudeAPIKey',
    'claudeCustomModelName',
    'cohereAPIKey',
    'cohereAPIModel',
    'deepSeekAPIKey',
    'deepSeekAPIModel',
    'cerebrasAPIKey',
    'cerebrasAPIModel',
    'teamoRouterAPIKey',
    'teamoRouterAPIModel',
    'openRouterAPIKey',
    'openRouterAPIModel',
    'fontSize',
    'uiFontSize',
    'iconSize',
    'noModelsAPISupport',
    'claudeThinking',
    'claudeThinkingLevel',
    'useCompactLookup',
] as const satisfies readonly (keyof ISettings)[]

const portableKeys = new Set<string>(webdavSettingKeys)
const deviceKeys = settingKeys.filter((key) => !portableKeys.has(key))
const builtinActions = new Map(defaultActionSettings.actions.map((action) => [action.syncId, action]))

export type SettingsSnapshot = Record<string, unknown>
export interface SettingsChanges extends SettingsSnapshot {
    actionSettings?: ActionSettingsSnapshot
    expectedActions?: SyncedAction[]
}

export type ConflictPreference = 'local' | 'remote'
export type Fingerprint = (value: unknown) => Promise<string>

export interface SyncBaseline {
    salt: string
    fingerprints: Record<string, string>
    actionOrder?: string[]
}

export interface ConflictItem {
    key: string
    action?: string
}

interface MergeOptions {
    local: SettingsSnapshot
    remote: SettingsSnapshot
    fingerprint: Fingerprint
    baseline?: SyncBaseline
    preference?: ConflictPreference
}

export async function mergeSettings({ local, remote, fingerprint, baseline, preference }: MergeOptions) {
    const merged = { ...remote }
    // Older builds could have uploaded device-local values. Remove those on the next write.
    for (const key of deviceKeys) {
        delete merged[key]
    }
    const changes: SettingsChanges = {}
    const conflicts: ConflictItem[] = []
    const fingerprints: Record<string, string> = {}

    async function choose<T>(item: ConflictItem, left: T, right: T, initial: T): Promise<T> {
        const base = baseline?.fingerprints[item.key] ?? (await fingerprint(initial))
        if (isEqual(left, right) || (await fingerprint(left)) === base) {
            return right
        }
        if ((await fingerprint(right)) === base) {
            return left
        }
        conflicts.push(item)
        return preference === 'local' ? left : right
    }

    for (const key of webdavSettingKeys) {
        const left = local[key] ?? null
        const right = remote[key]
        // Preserve unknown remote values for clients that can use them.
        if (!isSettingValue(key, left) || (right !== undefined && !isSettingValue(key, right))) {
            // Retain the last known baseline for a temporarily unsupported value.
            const previous = baseline?.fingerprints[key]
            if (previous) fingerprints[key] = previous
            continue
        }
        const value = right === undefined ? left : await choose({ key }, left, right, null)
        if (value !== null || right !== undefined) merged[key] = value
        if (!isEqual(left, value)) changes[key] = value
        fingerprints[key] = await fingerprint(value)
    }

    let actionOrder = baseline?.actionOrder
    const leftActions = local.actionSettings
    const rightActions = remote.actionSettings
    if (isActionSettings(leftActions) && (rightActions === undefined || isActionSettings(rightActions))) {
        const actions = rightActions === undefined ? leftActions : await mergeActions(leftActions, rightActions)
        merged.actionSettings = actions
        if (!isEqual(leftActions, actions)) {
            changes.actionSettings = actions
            changes.expectedActions = leftActions.actions
        }
        await Promise.all(
            actions.actions.map(async (action) => {
                fingerprints[`action:${action.syncId}`] = await fingerprint(action)
            })
        )
        fingerprints.defaultAction = await fingerprint(actions.defaultAction)
        actionOrder = actions.actions.map((action) => action.syncId)
    } else {
        for (const [key, value] of Object.entries(baseline?.fingerprints ?? {})) {
            if (key.startsWith('action:') || key === 'defaultAction') fingerprints[key] = value
        }
    }
    return { merged, changes, conflicts, fingerprints, actionOrder }

    async function mergeActions(
        left: ActionSettingsSnapshot,
        right: ActionSettingsSnapshot
    ): Promise<ActionSettingsSnapshot> {
        const leftById = new Map(left.actions.map((action) => [action.syncId, action]))
        const rightById = new Map(right.actions.map((action) => [action.syncId, action]))
        const ids = new Set([...rightById.keys(), ...leftById.keys()])
        const combined = new Map<string, ActionSettingsSnapshot['actions'][number]>()
        for (const id of ids) {
            const initial = builtinActions.get(id) ?? null
            // A missing built-in action may come from a client with an older built-in list.
            const localAction = leftById.get(id) ?? initial
            const remoteAction = rightById.get(id) ?? initial
            const selected = await choose(
                { key: `action:${id}`, action: localAction?.name ?? remoteAction?.name },
                localAction,
                remoteAction,
                initial
            )
            if (selected) combined.set(id, selected)
        }

        // Compare only actions present on both sides, so additions/deletions do not create order conflicts.
        const shared = new Set([...combined.keys()].filter((id) => leftById.has(id) && rightById.has(id)))
        const baselineIds = new Set(actionOrder?.filter((id) => shared.has(id)))
        const localOrder = [...leftById.keys()].filter((id) => baselineIds.has(id))
        const remoteOrder = [...rightById.keys()].filter((id) => baselineIds.has(id))
        const previousOrder = (actionOrder ?? []).filter((id) => baselineIds.has(id))
        const localReordered = !isEqual(localOrder, previousOrder)
        const remoteReordered = !isEqual(remoteOrder, previousOrder)
        const orderConflict = localReordered && remoteReordered && !isEqual(localOrder, remoteOrder)
        if (orderConflict) conflicts.push({ key: 'actionOrder' })
        const preferLocalOrder = localReordered && (!orderConflict || preference === 'local')
        const ordered = preferLocalOrder ? new Set([...leftById.keys(), ...rightById.keys()]) : ids

        const selected = await choose(
            { key: 'defaultAction' },
            left.defaultAction,
            right.defaultAction,
            defaultActionSettings.defaultAction
        )
        return {
            actions: [...ordered].flatMap((id) => {
                const action = combined.get(id)
                return action ? [action] : []
            }),
            defaultAction:
                selected && (selected === 'nop' || combined.has(selected))
                    ? selected
                    : defaultActionSettings.defaultAction,
        }
    }
}
