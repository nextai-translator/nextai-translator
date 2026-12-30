import { OPENAI_CHAT_COMPLETIONS_API_PATH, OPENAI_RESPONSES_API_PATH } from '../openai-api-path'
import { getUniversalFetch } from '../universal-fetch'
import { getSettings } from '../utils'
import { AbstractOpenAI } from './abstract-openai'
import { IModel } from './interfaces'
import { readModelList } from './model-list'

const XINDU_ORIGIN = 'https://xindu.xyz'

export class Xindu extends AbstractOpenAI {
    async listModels(apiKey: string | undefined): Promise<IModel[]> {
        const key = apiKey?.trim()
        if (!key) {
            return []
        }
        const fetcher = getUniversalFetch()
        const response = await fetcher(`${XINDU_ORIGIN}/v1/models`, {
            method: 'GET',
            headers: { Authorization: `Bearer ${key}` },
        })
        return (await readModelList(response)).map(({ id }) => ({ id, name: id }))
    }

    async getAPIModel(): Promise<string> {
        return (await getSettings()).xinduAPIModel
    }

    async getAPIKey(): Promise<string> {
        const key = (await getSettings()).xinduAPIKey?.trim()
        if (!key) {
            throw new Error('Xindu API Key is required')
        }
        return key
    }

    async getAPIURL(): Promise<string> {
        return XINDU_ORIGIN
    }

    async getAPIURLPath(model: string): Promise<string> {
        return model === 'gpt-6.3-astra' ? OPENAI_RESPONSES_API_PATH : OPENAI_CHAT_COMPLETIONS_API_PATH
    }
}
