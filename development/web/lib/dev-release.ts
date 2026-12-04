import { stat } from 'node:fs/promises'
import path from 'node:path'
export const devRelease = {
  filename: 'InferionSetup-DEV.exe',
  workerVersion: '0.8.9-dev',
  sequence: 44,
  size: 12249581,
  sha256: 'eb75651afc672dcdd0cc84125db0c649d62c5ffa5917faf7a8f543afb6f9272b',
} as const
export function devReleasePath() { return path.join(process.cwd(), 'private-releases', devRelease.filename) }
export async function devReleaseAvailable() {
  if (process.env.INFERION_WEB_PREVIEW !== '1') return false
  try { const file = await stat(devReleasePath()); return file.isFile() && file.size === devRelease.size } catch { return false }
}
