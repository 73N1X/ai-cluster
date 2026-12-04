import { cookies } from 'next/headers'
export type WebSession = { username: string; role: 'admin' | 'user'; csrf: string }
export async function readWebSession(): Promise<WebSession | null> {
  const cookie = (await cookies()).get('__Host-inferion_stable')?.value
  if (!cookie || !/^[a-f0-9]{64}$/.test(cookie)) return null
  const response = await fetch('http://127.0.0.1:8090/api/web/session', {
    headers: { Cookie: `__Host-inferion_stable=${cookie}` }, cache: 'no-store', signal: AbortSignal.timeout(5000), redirect: 'error',
  })
  if (response.status === 401) return null
  if (!response.ok) throw new Error('Authentication service unavailable')
  const s = await response.json() as WebSession
  if (!['admin','user'].includes(s.role) || typeof s.username !== 'string' || !/^[a-f0-9]{64}$/.test(s.csrf)) throw new Error('Invalid session response')
  return s
}
