export interface FilterableModelOption {
    id: string
    name: string
}

export function filterModelOptions<T extends FilterableModelOption>(options: T[], query: string): T[] {
    const q = query.trim().toLowerCase()
    return options.filter((option) => option.id.toLowerCase().includes(q) || option.name.toLowerCase().includes(q))
}

const snapshotDate =
    /(?:^|[-_. ])(?:(?:19|20)\d{2}(?:[-_.]\d{2}[-_.]\d{2}|\d{4})|\d{2}[-_.](?:19|20)\d{2})(?=$|[-_. :])/g
const shortSnapshotDate =
    /(?:[-_.](?:preview|exp)[-_.]\d{2}[-_.]\d{2}|^gpt-.*[-_.](?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01]))(?=$|[-_. :])/i

function modelIdWithoutNamespace(id: string): string {
    return id.slice(id.lastIndexOf('/') + 1)
}

export function isDatedModel(option: FilterableModelOption): boolean {
    const model = modelIdWithoutNamespace(option.id)
    return model.replace(snapshotDate, '') !== model || shortSnapshotDate.test(model)
}

function generation(id: string): number[] {
    const model = modelIdWithoutNamespace(id).replace(snapshotDate, '')
    // Ignore size suffixes such as 70b and dated snapshots such as 20260101.
    const version = model.match(/(?:^|[-_. ])v?(\d{1,2}(?:[.-]\d{1,2})*)(?=o?(?:$|[-_. ]))/i)
    return version?.[1].split(/[.-]/).map(Number) ?? []
}

export function sortModelOptions<T extends FilterableModelOption>(options: T[]): T[] {
    return options
        .map((option) => ({ option, version: generation(option.id) }))
        .sort((a, b) => {
            for (let i = 0; i < Math.max(a.version.length, b.version.length); i += 1) {
                const difference = (b.version[i] ?? 0) - (a.version[i] ?? 0)
                if (difference !== 0) return difference
            }
            return 0
        })
        .map(({ option }) => option)
}
