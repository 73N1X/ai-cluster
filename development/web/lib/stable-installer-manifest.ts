
import { createPublicKey, verify } from 'node:crypto'

const origin =
  'https://clusternode.prestapp.xyz'

const directory =
  '/downloads/desktop/stable/windows/amd64'

const manifestLimit = 65536

async function fetchManifest(): Promise<Buffer> {

  const response = await fetch(
    `${origin}${directory}/manifest.json`,
    {
      method: 'GET',
      cache: 'no-store',
      redirect: 'error',
      signal: AbortSignal.timeout(5000),
      headers: {
        Accept: 'application/json',
      },
    },
  )

  if (!response.ok || !response.body)
    throw new Error('Manifest unavailable')

  const reader = response.body.getReader()
  const chunks: Uint8Array[] = []

  let total = 0

  try {

    while (true) {

      const {done, value} = await reader.read()

      if (done) break

      total += value.byteLength

      if (total > manifestLimit) {
        await reader.cancel()
        throw new Error('Manifest exceeds size limit')
      }

      chunks.push(value)
    }

  } finally {

    reader.releaseLock()

  }

  return Buffer.concat(chunks, total)
}

const publicKey = createPublicKey("-----BEGIN PUBLIC KEY-----\nMCowBQYDK2VwAyEACYwrplQD6N2iDO9lbpeO91X+TBTC+mPHJl1L0Ybg6YM=\n-----END PUBLIC KEY-----\n")

const versionPattern = /^[0-9]+\.[0-9]+\.[0-9]+$/
const hashPattern = /^[a-f0-9]{64}$/

export type StableInstaller = {
  filename: string
  workerVersion: string
  desktopVersion: string
  sequence: number
  size: number
  sha256: string
  publishedAt: string
  downloadURL: string
}

export async function readStableInstaller():
  Promise<StableInstaller | null> {

  try {

    const raw = await fetchManifest()

    if (!raw.length || raw.length > manifestLimit)
      return null

    const envelope = JSON.parse(raw.toString('utf8'))

    if (typeof envelope.payload !== 'string' ||
        typeof envelope.signature !== 'string')
      return null

    const payload = Buffer.from(envelope.payload, 'base64')
    const signature = Buffer.from(envelope.signature, 'base64')

    if (signature.length !== 64 ||
        !verify(null, payload, publicKey, signature))
      return null

    const m = JSON.parse(payload.toString('utf8'))

    if (m.schema !== 1 ||
        m.component !== 'installer' ||
        m.channel !== 'stable' ||
        m.os !== 'windows' ||
        m.arch !== 'amd64')
      return null

    if (typeof m.version !== 'string' ||
        !versionPattern.test(m.version) ||
        typeof m.worker_version !== 'string' ||
        !versionPattern.test(m.worker_version) ||
        typeof m.desktop_version !== 'string' ||
        !versionPattern.test(m.desktop_version))
      return null

    if (!Number.isSafeInteger(m.sequence) ||
        m.sequence <= 0 ||
        !Number.isSafeInteger(m.size) ||
        m.size <= 0 ||
        m.size > 256 * 1024 * 1024 ||
        typeof m.sha256 !== 'string' ||
        !hashPattern.test(m.sha256))
      return null

    if (m.filename !== `InferionSetup-${m.version}.exe`)
      return null

    if (typeof m.published_at !== 'string' ||
        !Number.isFinite(Date.parse(m.published_at)))
      return null

    const artifact = await fetch(
      `${origin}${directory}/${m.filename}`,
      {
        method: 'HEAD',
        cache: 'no-store',
        redirect: 'error',
        signal: AbortSignal.timeout(5000),
      },
    )

    if (!artifact.ok ||
        Number(artifact.headers.get('content-length')) !== m.size)
      return null

    return {
      filename: m.filename,
      workerVersion: m.worker_version,
      desktopVersion: m.desktop_version,
      sequence: m.sequence,
      size: m.size,
      sha256: m.sha256,
      publishedAt: m.published_at,
      downloadURL:
        `/downloads/desktop/stable/windows/amd64/${m.filename}`,
    }

  } catch (error) {

    console.warn(
      '[Inferion release] Metadata verification unavailable:',
      error instanceof Error ? error.message : 'Unknown error',
    )

    return null
  }
}
