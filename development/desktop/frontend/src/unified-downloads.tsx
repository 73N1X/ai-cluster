import {useEffect,useRef,useState} from 'react'
import {Call} from '@wailsio/runtime'

import {
  Download, Monitor, Cpu, Box, Layers,
  CheckCircle2, ShieldCheck, Clock3,
  AlertCircle, RefreshCw, ArrowRight
} from 'lucide-react'

export type Transfer = {
  id:string
  kind:string
  name:string
  state:string
  received_bytes:number
  total_bytes:number
  bytes_per_second?:number
  eta_seconds?:number
  started_at:string
  updated_at:string
  finished_at?:string
}

type DesktopDownload = {
  status:string
  version?:string
  downloaded:number
  total:number
  bytes_per_second?:number
  error?:string
}

export type UnifiedDownloads = {
  worker?:{
    transfers:Transfer[]|null
    measured_at:string
  }
  desktop:DesktopDownload
  measured_at:string
}

const valid = (n:unknown):n is number =>
  typeof n === 'number' && Number.isFinite(n) && n >= 0

const bytes = (n?:number):string => {
  if (!valid(n)) return '—'

  if (n >= 1073741824)
    return `${(n/1073741824).toFixed(2)} GiB`

  if (n >= 1048576)
    return `${(n/1048576).toFixed(2)} MiB`

  if (n >= 1024)
    return `${(n/1024).toFixed(1)} KiB`

  return `${Math.floor(n)} B`
}

const eta = (seconds?:number):string => {
  if (!valid(seconds)) return '—'

  if (seconds < 60)
    return `${Math.ceil(seconds)} sec`

  if (seconds < 3600)
    return `${Math.ceil(seconds/60)} min`

  return `${(seconds/3600).toFixed(1)} hr`
}

const percent = (
  received:number,
  total:number
):number|undefined =>
  valid(received) && valid(total) && total > 0
    ? Math.min(100,received/total*100)
    : undefined

const desktopActive = (status?:string) =>
  ['checking','downloading','installing'].includes(status||'')

export function useUnifiedDownloads() {

  const [data,setData] = useState<UnifiedDownloads>()
  const previous = useRef<{
    downloaded:number
    total:number
    at:number
  }|undefined>(undefined)

  useEffect(()=>{

    let stopped = false
    let timer:ReturnType<typeof setTimeout>|undefined

    const refresh = async () => {

      try {

        const next = await Call.ByName(
          'main.DesktopService.GetUnifiedDownloads'
        ) as UnifiedDownloads

        if (stopped) return

        const d = next.desktop
        const now = performance.now()
        const old = previous.current

        if (d.status === 'downloading') {

          if (old &&
              old.total === d.total &&
              d.downloaded >= old.downloaded &&
              now > old.at) {

            d.bytes_per_second =
              (d.downloaded-old.downloaded) /
              ((now-old.at)/1000)
          }

          previous.current = {
            downloaded:d.downloaded,
            total:d.total,
            at:now
          }

        } else {

          previous.current = undefined
        }

        setData(next)

      } catch {

        if (!stopped) {
          previous.current = undefined
          setData(undefined)
        }

      } finally {

        if (!stopped)
          timer = setTimeout(refresh,1500)
      }
    }

    void refresh()

    return ()=>{
      stopped = true
      if (timer) clearTimeout(timer)
    }

  },[])

  return data
}

function TransferProgress({
  received,total
}:{
  received:number
  total:number
}) {

  const value = percent(received,total)

  if (value === undefined) return null

  return <>
    <div className="ud-progress-label">
      <span>{bytes(received)} / {bytes(total)}</span>
      <strong>{value.toFixed(1)}%</strong>
    </div>

    <div className="ud-progress"
      role="progressbar"
      aria-label="Download progress"
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={value}>
      <span style={{width:`${value}%`}}/>
    </div>
  </>
}

function transferIcon(kind:string) {

  const value = kind.toLowerCase()

  if (value.includes('model')) return Box
  if (value.includes('runtime')) return Layers
  if (value.includes('update')) return Cpu

  return Download
}

function TransferCard({item}:{item:Transfer}) {

  const Icon = transferIcon(item.kind)

  return <article className="ud-transfer">

    <div className="ud-transfer-header">

      <div className="ud-icon">
        <Icon size={22}/>
      </div>

      <div className="ud-transfer-name">
        <strong>{item.name}</strong>
        <small>{item.kind.replaceAll('_',' ')}</small>
      </div>

      <span className="ud-status">
        {item.state.replaceAll('_',' ')}
      </span>

    </div>

    <TransferProgress
      received={item.received_bytes}
      total={item.total_bytes}/>

    {!item.finished_at && <div className="ud-meta">

      <span>
        <Download size={14}/>
        {valid(item.bytes_per_second)
          ? `${bytes(item.bytes_per_second)}/s`
          : 'Measuring speed'}
      </span>

      <span>
        <Clock3 size={14}/>
        ETA {eta(item.eta_seconds)}
      </span>

    </div>}

    {item.finished_at && <small>
      {new Date(item.finished_at).toLocaleString()}
    </small>}

  </article>
}

export function UnifiedDownloadsView({
  data,openUpdates
}:{
  data?:UnifiedDownloads
  openUpdates:()=>void
}) {

  const transfers = data?.worker?.transfers||[]
  const active = transfers.filter(t=>!t.finished_at)
  const recent = transfers.filter(t=>!!t.finished_at)

  const desktop = data?.desktop

  const showDesktop = desktop &&
    !['idle','up_to_date',''].includes(desktop.status)

  const speedValues = [
    ...active.map(t=>t.bytes_per_second),
    ...(desktop?.status==='downloading'
      ? [desktop.bytes_per_second]
      : [])
  ].filter(valid)

  const speed = speedValues.reduce((a,b)=>a+b,0)

  const activeCount = active.length +
    Number(desktopActive(desktop?.status))

  const desktopRemaining =
    desktop && valid(desktop.bytes_per_second) &&
    desktop.bytes_per_second>0
      ? Math.max(0,desktop.total-desktop.downloaded) /
        desktop.bytes_per_second
      : undefined

  return <div className="ud-center">

    <p className="ud-description">
      Live software, runtime and model transfers.
      Download verification remains managed by the original services.
    </p>

    <div className="ud-metrics">

      <div>
        <small>MEASURED DOWNLOAD SPEED</small>
        <strong>
          {speedValues.length ? `${bytes(speed)}/s` : '—'}
        </strong>
      </div>

      <div>
        <small>ACTIVE TRANSFERS</small>
        <strong>{data ? activeCount : '—'}</strong>
      </div>

      <div>
        <small>RECENT WORKER TRANSFERS</small>
        <strong>{data?.worker ? recent.length : '—'}</strong>
      </div>

    </div>

    <section className="ud-panel">

      <h3><Download size={19}/> Active downloads</h3>

      {active.map(item=>
        <TransferCard key={item.id} item={item}/>
      )}

      {showDesktop && <article className="ud-transfer">

        <div className="ud-transfer-header">

          <div className="ud-icon">
            <Monitor size={22}/>
          </div>

          <div className="ud-transfer-name">

            <strong>
              Inferion Desktop {desktop.version||''}
            </strong>

            <small>Software update · Stable</small>

          </div>

          <span className="ud-status">
            {desktop.status==='ready'
              ? 'Ready to install'
              : desktop.status.replaceAll('_',' ')}
          </span>

        </div>

        {desktop.total>0 && <TransferProgress
          received={desktop.downloaded}
          total={desktop.total}/>}

        {desktop.status==='downloading' &&
          <div className="ud-meta">

            <span>
              <Download size={14}/>
              {valid(desktop.bytes_per_second)
                ? `${bytes(desktop.bytes_per_second)}/s`
                : 'Measuring speed'}
            </span>

            <span>
              <Clock3 size={14}/>
              ETA {eta(desktopRemaining)}
            </span>

          </div>}

        {desktop.status==='ready' && <>

          <p className="ud-verified">
            <ShieldCheck size={17}/>
            Download complete. Signature and checksum verified.
          </p>

          <button className="live-action action-primary"
            onClick={openUpdates}>
            Manage installation <ArrowRight size={16}/>
          </button>

        </>}

        {desktop.status==='error' && <p>
          <AlertCircle size={16}/>
          {' '}Desktop update requires attention.
          Check the Updates section.
        </p>}

      </article>}

      {!active.length && !showDesktop &&

        <div className="ud-empty">
          <CheckCircle2 size={28}/>
          <strong>
            {data?.worker
              ? 'No active downloads'
              : 'Worker download telemetry unavailable'}
          </strong>
          <small>
            Downloads appear here when a transfer starts.
          </small>
        </div>}

      {!data?.worker && <p className="ud-description">
        Waiting for fresh authenticated Worker telemetry.
      </p>}

    </section>

    <section className="ud-panel">

      <h3><Clock3 size={19}/> Recent downloads</h3>

      {recent.length
        ? recent.map(item=>
            <TransferCard key={item.id} item={item}/>
          )
        : <p>No recent Worker transfers available.</p>}

      <small>
        History reflects the current Worker session.
        A completed transfer is not necessarily an installed component.
      </small>

    </section>

  </div>
}

export function UnifiedDownloadIndicator({
  data,openDownloads,openUpdates
}:{
  data?:UnifiedDownloads
  openDownloads:()=>void
  openUpdates:()=>void
}) {

  const active = (data?.worker?.transfers||[])
    .filter(t=>!t.finished_at).length

  const desktop = data?.desktop

  const count = active +
    Number(desktopActive(desktop?.status))

  const ready = desktop?.status==='ready'

  return <div className="ud-titlebar-actions">

    {ready && <button
      className="ud-ready-button"
      onClick={openUpdates}>
      <RefreshCw size={15}/>
      Update ready
    </button>}

    <button
      className="ud-download-button"
      onClick={openDownloads}
      title="View all downloads"
      aria-label={`Downloads, ${count} active transfers`}>
      <Download size={17}/>
      {count>0 && <span>{count}</span>}
    </button>

  </div>
}
