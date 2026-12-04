import { redirect } from 'next/navigation'
import { readWebSession } from '@/lib/web-session'
import LiveConsole from '@/components/live-console'
export const dynamic='force-dynamic'
export default async function AdminPage(){const s=await readWebSession();if(!s)redirect('/login');if(s.role!=='admin')redirect('/dashboard');return <LiveConsole session={s}/>}
