import { isEqual } from 'underscore'
import { isRecord, isSettingValue, settingKeys } from './settings-schema'
import {
    defaultActionSettings,
    isActionSelection,
    isSyncedAction,
    type ActionSyncChanges,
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
    'miniMaxM4ThinkingLevel',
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
    'brocodingAPIKey',
    'brocodingAPIModel',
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
    actionChanges?: ActionSyncChanges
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

interface ActionCollection {
    actions: unknown[]
    defaultAction: unknown
}

function readActionCollection(value: unknown): ActionCollection | undefined {
    if (!isRecord(value) || !Array.isArray(value.actions)) {
        return undefined
    }
    return { actions: value.actions, defaultAction: value.defaultAction }
}

function actionID(value: unknown): string | undefined {
    return isRecord(value) && typeof value.syncId === 'string' ? value.syncId : undefined
}

function indexActions(actions: unknown[]) {
    const supported = new Map<string, SyncedAction>()
    const seen = new Set<string>()
    const unsupported = new Set<string>()
    for (const action of actions) {
        const id = actionID(action)
        if (id === undefined) continue
        if (seen.has(id) || !isSyncedAction(action)) {
            unsupported.add(id)
            supported.delete(id)
        } else {
            supported.set(id, action)
        }
        seen.add(id)
    }
    return { supported, unsupported }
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
    const left = readActionCollection(local.actionSettings)
    const right = readActionCollection(remote.actionSettings)
    if (left && (right || remote.actionSettings === undefined)) {
        await mergeActions(left, right)
    } else {
        for (const [key, value] of Object.entries(baseline?.fingerprints ?? {})) {
            if (key.startsWith('action:') || key === 'defaultAction') fingerprints[key] = value
        }
    }
    return { merged, changes, conflicts, fingerprints, actionOrder }

    async function mergeActions(localActions: ActionCollection, remoteActions: ActionCollection | undefined) {
        const { supported: leftById, unsupported: leftUnsupported } = indexActions(localActions.actions)
        const { supported: rightById, unsupported: rightUnsupported } = indexActions(remoteActions?.actions ?? [])
        const blocked = new Set([...leftUnsupported, ...rightUnsupported])
        const remoteFirst = new Set([...rightById.keys(), ...leftById.keys()])
        const combined = new Map<string, SyncedAction>()
        const deletedIds: string[] = []

        for (const id of remoteFirst) {
            const localAction = leftById.get(id)
            const remoteAction = rightById.get(id)
            if (blocked.has(id)) continue

            const selected =
                !remoteActions || (builtinActions.has(id) && (!localAction || !remoteAction))
                    ? localAction ?? remoteAction
                    : await choose(
                          { key: `action:${id}`, action: localAction?.name ?? remoteAction?.name },
                          localAction ?? null,
                          remoteAction ?? null,
                          builtinActions.get(id) ?? null
                      )
            if (selected) {
                combined.set(id, selected)
                fingerprints[`action:${id}`] = await fingerprint(selected)
            } else if (localAction && !localAction.mode) {
                deletedIds.push(id)
            }
        }
        for (const id of blocked) {
            const key = `action:${id}`
            const previous = baseline?.fingerprints[key]
            if (previous) fingerprints[key] = previous
        }

        // Additions, deletions and opaque records cannot create an order conflict on their own.
        const shared = new Set([...combined.keys()].filter((id) => leftById.has(id) && rightById.has(id)))
        const previousOrder = (actionOrder ?? []).filter((id) => shared.has(id))
        const baselineIds = new Set(previousOrder)
        const localOrder = [...leftById.keys()].filter((id) => baselineIds.has(id))
        const remoteOrder = [...rightById.keys()].filter((id) => baselineIds.has(id))
        const localReordered = !isEqual(localOrder, previousOrder)
        const remoteReordered = !isEqual(remoteOrder, previousOrder)
        const orderConflict = localReordered && remoteReordered && !isEqual(localOrder, remoteOrder)
        if (orderConflict) conflicts.push({ key: 'actionOrder' })
        const ordered =
            localReordered && (!orderConflict || preference === 'local')
                ? new Set([...leftById.keys(), ...rightById.keys()])
                : remoteFirst
        const supportedActions = [...ordered].flatMap((id) => {
            const action = combined.get(id)
            return action ? [action] : []
        })
        actionOrder = supportedActions.map((action) => action.syncId)

        // Keep opaque remote entries and their metadata verbatim. Replace only supported slots.
        const queue = supportedActions.values()
        const remoteList = (remoteActions?.actions ?? []).flatMap((entry) => {
            const id = actionID(entry)
            if (id === undefined || blocked.has(id)) return [entry]
            const next = queue.next()
            return next.done ? [] : [next.value]
        })
        remoteList.push(...queue)

        const localList = [...ordered].flatMap((id) => {
            const action = blocked.has(id) ? leftById.get(id) : combined.get(id)
            return action ? [action] : []
        })
        const localDefault = localActions.defaultAction
        const remoteDefault = remoteActions?.defaultAction
        // A newer client's default may point at an opaque entry. Keep both selections until both are supported.
        const canSelect = (value: unknown): value is string | null =>
            isActionSelection(value, remoteFirst) && (typeof value !== 'string' || !blocked.has(value))
        const defaultMode = defaultActionSettings.defaultAction
        const localFallback = localList.some((action) => action.syncId === defaultMode) ? defaultMode : null
        let remoteSelection = remoteDefault
        let localSelection: string | null | undefined
        if (canSelect(localDefault) && (remoteDefault === undefined || canSelect(remoteDefault))) {
            const selected =
                remoteDefault === undefined
                    ? localDefault
                    : await choose({ key: 'defaultAction' }, localDefault, remoteDefault, defaultMode)
            if (selected && (selected === 'nop' || combined.has(selected))) {
                remoteSelection = selected
                localSelection = selected
            } else {
                remoteSelection = remoteList.some((entry) => actionID(entry) === defaultMode) ? defaultMode : null
                localSelection = localFallback
            }
            if (remoteSelection === localSelection) fingerprints.defaultAction = await fingerprint(localSelection)
        } else {
            if (baseline?.fingerprints.defaultAction) fingerprints.defaultAction = baseline.fingerprints.defaultAction
            if (typeof localDefault === 'string' && deletedIds.includes(localDefault)) localSelection = localFallback
        }

        merged.actionSettings = {
            ...(isRecord(remote.actionSettings) ? remote.actionSettings : {}),
            actions: remoteList,
            ...(remoteSelection === undefined ? {} : { defaultAction: remoteSelection }),
        }
        if (
            !isEqual([...leftById.values()], localList) ||
            (localSelection !== undefined && localSelection !== localDefault)
        ) {
            changes.actionChanges = {
                actions: localList,
                defaultAction: localSelection,
                expected: localActions.actions,
                deletedIds,
            }
        }
    }
}
