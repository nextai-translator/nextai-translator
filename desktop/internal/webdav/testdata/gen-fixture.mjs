// Writes ts-v0.6.62.json (node gen-fixture.mjs > ts-v0.6.62.json) with the
// encryption and fingerprint code of src/common/webdav-sync.ts (v0.6.62),
// unchanged but for the types, to write a settings file as TS writes it.
import { webcrypto as crypto } from 'node:crypto'
const isRecord = (value) => value !== null && typeof value === 'object' && !Array.isArray(value)
function base64(bytes) { return btoa(Array.from(bytes, (value) => String.fromCharCode(value)).join('')) }
function fromBase64(value) { return Uint8Array.from(atob(value), (char) => char.charCodeAt(0)) }
async function deriveKey(passphrase, salt) {
    const secret = await crypto.subtle.importKey('raw', new TextEncoder().encode(passphrase), 'PBKDF2', false, ['deriveKey'])
    return crypto.subtle.deriveKey({ name: 'PBKDF2', hash: 'SHA-256', salt, iterations: 600000 }, secret, { name: 'AES-GCM', length: 256 }, false, ['encrypt', 'decrypt'])
}
async function createFingerprint(passphrase, salt) {
    const encoder = new TextEncoder()
    const secret = await crypto.subtle.importKey('raw', encoder.encode(passphrase), 'PBKDF2', false, ['deriveKey'])
    const key = await crypto.subtle.deriveKey({ name: 'PBKDF2', hash: 'SHA-256', salt: fromBase64(salt), iterations: 600000 }, secret, { name: 'HMAC', hash: 'SHA-256', length: 256 }, false, ['sign'])
    return async (value) => {
        const canonical = JSON.stringify(value, (_key, item) => isRecord(item) ? Object.fromEntries(Object.keys(item).sort().map((name) => [name, item[name]])) : item)
        const digest = await crypto.subtle.sign('HMAC', key, encoder.encode(canonical))
        return base64(new Uint8Array(digest))
    }
}
async function encryptSettings(settings, passphrase) {
    const salt = crypto.getRandomValues(new Uint8Array(16))
    const iv = crypto.getRandomValues(new Uint8Array(12))
    const key = await deriveKey(passphrase, salt)
    const ciphertext = await crypto.subtle.encrypt({ name: 'AES-GCM', iv }, key, new TextEncoder().encode(JSON.stringify(settings)))
    return JSON.stringify({ version: 1, salt: base64(salt), iv: base64(iv), data: base64(new Uint8Array(ciphertext)) })
}
const builtins = [
    ['Translate', 'translate', 'MdOutlineGTranslate'], ['Polishing', 'polishing', 'MdPalette'],
    ['Summarize', 'summarize', 'MdOutlineSummarize'], ['Analyze', 'analyze', 'MdOutlineAnalytics'],
    ['Explain Code', 'explain-code', 'MdCode'],
].map(([name, mode, icon]) => ({ name, mode, icon, syncId: `mode:${mode}` }))
const snapshot = {
    apiKeys: 'test-api-key-汉字',
    provider: 'Gemini',
    geminiAPIKey: 'gemini-key',
    geminiAPIModel: 'gemini-2.5-flash',
    automaticCheckForUpdates: false,
    fontSize: 17,
    uiFontSize: 0,
    geminiAPIURL: '',
    themeType: 'dark',
    miniMaxAPIURL: 'https://api.minimaxi.com',
    futureField: { keep: true },
    actionSettings: {
        actions: [
            { ...builtins[0], provider: 'Gemini', apiModel: 'gemini-2.5-pro' },
            ...builtins.slice(1),
            {
                name: 'Pirate',
                icon: 'GiPirateHat',
                rolePrompt: 'You are a pirate </script> & "friends"',
                commandPrompt: 'Say: ${text}\n\tnow',
                outputRenderingFormat: 'markdown',
                thinking: true,
                thinkingLevel: 'high',
                syncId: 'custom:2f1e6c6a-3b9a-4c41-9f0e-6d2b8f1a7c55',
            },
        ],
        defaultAction: 'custom:2f1e6c6a-3b9a-4c41-9f0e-6d2b8f1a7c55',
    },
}
const passphrase = 'correct horse battery'
const salt = 'AAECAwQFBgcICQoLDA0ODw=='
const fingerprint = await createFingerprint(passphrase, salt)
const values = [snapshot, null, 'Arr  <b>&', 15, 0.1, 1e21, 1e-7, [1, 'two', { b: 2, a: 1 }], { remote: undefined, etag: null }]
const fingerprints = []
for (const value of values) fingerprints.push(await fingerprint(value))
console.log(JSON.stringify({
    passphrase,
    file: await encryptSettings(snapshot, passphrase),
    snapshot,
    salt,
    fingerprints: values.map((value, i) => ({ value: value?.remote === undefined && value?.etag === null ? { etag: null } : value, fingerprint: fingerprints[i] })),
}, null, 1))
