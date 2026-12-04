import { notFound } from 'next/navigation'
import WorkerDesktop from '@/components/worker-desktop'
export const dynamic = 'force-dynamic'
export default function WorkerPage() {
  if (process.env.INFERION_WEB_PREVIEW !== '1') notFound()
  return <WorkerDesktop />
}
