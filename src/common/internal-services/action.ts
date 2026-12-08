import { v4 as uuidv4 } from 'uuid'
import { isEqual } from 'underscore'
import { builtinActionModes } from '../constants'
import { Provider } from '../engines'
import type { ThinkingLevel } from '../engines/interfaces'
import { TranslateMode } from '../translate'
import { Action, ActionOutputRenderingFormat, getLocalDB } from './db'
import {
    actionSyncId,
    getActionSettings,
    isActionSelection,
    isSyncedAction,
    type ActionSyncChanges,
} from '../webdav-action-settings'

export interface ICreateActionOption {
    name: string
    mode?: TranslateMode
    icon?: string
    rolePrompt?: string
    commandPrompt?: string
    outputRenderingFormat?: ActionOutputRenderingFormat
    provider?: Provider
    apiModel?: string
    thinking?: boolean
    thinkingLevel?: ThinkingLevel
}

export interface IUpdateActionOption {
    idx?: number
    name?: string
    mode?: TranslateMode
    icon?: string
    rolePrompt?: string
    commandPrompt?: string
    outputRenderingFormat?: ActionOutputRenderingFormat
    provider?: Provider | null
    apiModel?: string | null
    thinking?: boolean | null
    thinkingLevel?: ThinkingLevel | null
}

export interface IActionInternalService {
    create(opt: ICreateActionOption): Promise<Action>
    update(action: Action, opt: IUpdateActionOption): Promise<Action>
    bulkPut(actions: Action[]): Promise<void>
    applySyncedActions(changes: ActionSyncChanges): Promise<string | null | undefined>
    get(id: number): Promise<Action | undefined>
    getByMode(mode: string): Promise<Action | undefined>
    delete(id: number): Promise<void>
    list(): Promise<Action[]>
    count(): Promise<number>
}

class ActionInternalService implements IActionInternalService {
    private get db() {
        return getLocalDB()
    }

    async create(opt: ICreateActionOption): Promise<Action> {
        if (!opt.name) {
            throw new Error('name is required')
        }
        return this.db.transaction('rw', this.db.action, async () => {
            const now = new Date().valueOf().toString()
            const action: Action = {
                idx: await this.db.action.count(),
                name: opt.name,
                mode: opt.mode,
                syncId: opt.mode ? undefined : `custom:${uuidv4()}`,
                icon: opt.icon,
                rolePrompt: opt.rolePrompt,
                commandPrompt: opt.commandPrompt,
                outputRenderingFormat: opt.outputRenderingFormat,
                provider: opt.provider ?? undefined,
                apiModel: opt.apiModel ?? undefined,
                thinking: opt.thinking ?? undefined,
                thinkingLevel: opt.thinkingLevel ?? undefined,
                createdAt: now,
                updatedAt: now,
            }
            const id = await this.db.action.add(action)
            action.id = id as number
            return action
        })
    }

    async update(action: Action, opt: IUpdateActionOption): Promise<Action> {
        return this.db.transaction('rw', this.db.action, async () => {
            if (opt.idx !== undefined) {
                let actions: Action[]
                if (action.idx < opt.idx) {
                    actions = await this.db.action.where('idx').between(action.idx, opt.idx).toArray()
                    actions.forEach((a) => a.idx--)
                } else {
                    actions = await this.db.action.where('idx').between(opt.idx, action.idx).toArray()
                    actions.forEach((a) => a.idx++)
                }
                await this.db.action.bulkPut(actions)
            }
            const now = new Date().valueOf().toString()
            const newAction: Action = {
                ...action,
                updatedAt: now,
            }
            for (const [key, value] of Object.entries(opt)) {
                if (value === null || value === undefined) {
                    delete (newAction as unknown as Record<string, unknown>)[key]
                } else {
                    ;(newAction as unknown as Record<string, unknown>)[key] = value
                }
            }
            // Use put() instead of update() so that null/undefined clear sentinels
            // properly remove fields (surviving MV3 JSON IPC where undefined is stripped).
            await this.db.action.put(newAction)
            return newAction
        })
    }

    async bulkPut(actions: Action[]): Promise<void> {
        await this.db.action.bulkPut(actions)
    }

    async applySyncedActions(changes: ActionSyncChanges): Promise<string | null | undefined> {
        const ids = new Set(changes.actions.map((action) => action.syncId))
        if (
            !changes.actions.every(isSyncedAction) ||
            ids.size !== changes.actions.length ||
            (changes.defaultAction !== undefined && !isActionSelection(changes.defaultAction, ids))
        ) {
            throw new Error('Invalid synced actions')
        }
        return this.db.transaction('rw', this.db.action, async () => {
            const current = await this.db.action.orderBy('idx').toArray()
            if (!isEqual(getActionSettings(current, undefined).actions, changes.expected)) {
                throw new Error('Local actions changed during sync')
            }
            const existing = new Map(current.map((action) => [actionSyncId(action), action]))
            const deletedIds = new Set(changes.deletedIds)
            const deleted = current.filter((action) => !action.mode && deletedIds.has(actionSyncId(action)))
            const deletedLocalIds = new Set(deleted.map((action) => action.id))
            // Keep incompatible local rows untouched, including their positions.
            const reserved = new Set(
                current
                    .filter((action) => !ids.has(actionSyncId(action)) && !deletedLocalIds.has(action.id))
                    .map((action) => action.idx)
            )
            const now = Date.now().toString()
            let idx = 0
            const actions = changes.actions.map((action): Action => {
                const previous = existing.get(action.syncId)
                while (reserved.has(idx)) idx++
                return {
                    ...action,
                    idx: idx++,
                    id: previous?.id,
                    createdAt: previous?.createdAt ?? now,
                    updatedAt: now,
                }
            })
            await this.db.action.bulkDelete(deleted.map((action) => action.id!))
            const localIds = await this.db.action.bulkPut(actions, { allKeys: true })
            const selected = changes.actions.findIndex(({ syncId }) => syncId === changes.defaultAction)
            if (selected < 0) {
                return changes.defaultAction
            }
            return actions[selected].mode ?? String(localIds[selected])
        })
    }

    async get(id: number): Promise<Action | undefined> {
        return await this.db.action.get(id)
    }

    async getByMode(mode: string): Promise<Action | undefined> {
        return await this.db.action.where('mode').equals(mode).first()
    }

    async delete(id: number): Promise<void> {
        return this.db.transaction('rw', this.db.action, async () => {
            const action = await this.db.action.get(id)
            if (!action) {
                return
            }
            if (action.mode) {
                return
            }
            const actions = await this.db.action.where('idx').above(action.idx).toArray()
            actions.forEach((a) => a.idx--)
            await this.db.action.bulkPut(actions)
            return await this.db.action.delete(id)
        })
    }

    async list(): Promise<Action[]> {
        return this.db.transaction('rw', this.db.action, async () => {
            let count = await this.db.action.count()
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            const actions = await (this.db.action.orderBy('idx') as any).desc().toArray()
            builtinActionModes.forEach(async (m) => {
                const now = new Date().valueOf().toString()
                const action = actions.find((a: Action) => a.mode === m.mode)
                if (action) {
                    return
                }
                await this.db.action.add({
                    idx: count++,
                    name: m.name,
                    mode: m.mode,
                    icon: m.icon,
                    createdAt: now,
                    updatedAt: now,
                })
            })
            // eslint-disable-next-line @typescript-eslint/no-explicit-any
            return await (this.db.action.orderBy('idx') as any).toArray()
        })
    }

    async count(): Promise<number> {
        return await this.db.action.count()
    }
}

export const actionInternalService = new ActionInternalService()
