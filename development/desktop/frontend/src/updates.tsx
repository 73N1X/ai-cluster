import {useState} from 'react'
import {Call} from '@wailsio/runtime'
import {Cpu, Monitor, RefreshCw, ShieldCheck} from 'lucide-react'

type Release = {
  status: string
  version?: string
  sequence?: string
  size?: number
  published_at?: string
}

type DesktopDownload = {
  status: string
  version?: string
  downloaded: number
  total: number
  error?: string
}

export type StableUpdates = {
  download?: DesktopDownload
  desktop_version: string
  desktop_sequence: string
  checking: boolean
  checked_at?: string
  worker: Release
  desktop: Release
}

type WorkerVersion = {
  version: string
  release_sequence: string
}

const validSequence = (value?: string) =>
  !!value && /^[1-9][0-9]*$/.test(value)

export function newerRelease(
  release?: Release,
  installed?: string,
): boolean {

  if (release?.status !== 'verified' ||
      !validSequence(release.sequence) ||
      !validSequence(installed)) return false

  const remote = release.sequence!
  const local = installed!

  return remote.length > local.length ||
    (remote.length === local.length && remote > local)
}

const when = (value?: string) =>
  value && Number.isFinite(Date.parse(value))
    ? new Date(value).toLocaleString()
    : '—'

function statusText(
  release?: Release,
  installed?: string,
) {
  if (!release?.status) return 'Not checked yet'

  if (release.status === 'not_published')
    return 'No Desktop release published'

  if (release.status === 'verification_failed')
    return 'Release verification failed'

  if (release.status === 'check_failed')
    return 'Unable to check for updates'

  if (release.status !== 'verified')
    return 'Unknown release status'

  if (!validSequence(installed))
    return 'Installed sequence unavailable'

  if (newerRelease(release, installed))
    return 'Update available'

  if (release.sequence === installed)
    return 'Up to date'

  return 'Installed build is newer'
}

function KV({label, value}: {
  label: string
  value: string
}) {
  return <div className="live-kv">
    <span>{label}</span><b>{value}</b>
  </div>
}

function ReleaseCard({
  component, version, sequence, release,
}: {
  component: 'Worker' | 'Desktop'
  version?: string
  sequence?: string
  release?: Release
}) {
  const Icon = component === 'Worker' ? Cpu : Monitor
  const newer = newerRelease(release, sequence)

  const equal = release?.status === 'verified' &&
    validSequence(sequence) &&
    release.sequence === sequence

  return <section className="worker-panel live-panel">
    <div className="live-row">
      <Icon size={24}/>
      <div className="grow">
        <strong>Inferion {component}</strong>
        <small>{component === 'Worker'
          ? 'Inference engine'
          : 'Desktop management interface'}</small>
      </div>

      <span className={`live-chip ${
        newer ? 'warn' : equal ? 'ok' : ''
      }`}>{statusText(release, sequence)}</span>
    </div>

    <KV label="Installed version" value={version || '—'}/>
    <KV label="Installed sequence" value={sequence || '—'}/>
    <KV label="Latest verified version"
      value={release?.version || '—'}/>
    <KV label="Published sequence"
      value={release?.sequence || '—'}/>
    <KV label="Published at" value={when(release?.published_at)}/>
    <KV label="Package size" value={
      release?.size != null
        ? `${(release.size/1048576).toFixed(2)} MiB`
        : '—'
    }/>
    <KV label="Installation" value={
      component === 'Worker'
        ? 'Existing automatic Worker updater'
        : 'Automatic download · Install on restart'
    }/>

    {newer && component === 'Desktop' &&
      <p>A new Desktop release is available.
        Download it and restart Desktop when convenient.</p>}
  </section>
}


function DesktopDownloadPanel({
  download, available,
}: {
  download?: DesktopDownload
  available: boolean
}) {

  const [message, setMessage] = useState('')

  const [installing,setInstalling] = useState(false)
  const [deferred,setDeferred] = useState(false)

  const installNow = async () => {

    setInstalling(true)

    try {

      const result = await Call.ByName(
        'main.DesktopService.InstallDesktopUpdate'
      ) as string

      setMessage(result)

    } catch {

      setMessage('Desktop installation request ended. Check whether the application restarts.')

    } finally {

      setInstalling(false)
    }
  }

  const downloading = download?.status === 'downloading'
  const ready = download?.status === 'ready'
  const checking = download?.status === 'checking'

  const percent = download && download.total > 0
    ? Math.max(0, Math.min(
        100, download.downloaded / download.total * 100
      ))
    : 0

  const request = async () => {

    try {

      const queued = await Call.ByName(
        'main.DesktopService.DownloadDesktopUpdate'
      ) as boolean

      setMessage(queued
        ? 'Download requested.'
        : 'Download already requested or unavailable.')

    } catch {

      setMessage('Native download service unavailable.')

    }
  }

  if (!available && !downloading && !ready &&
      !checking && download?.status !== 'error') {

    return null
  }

  return <section className="worker-panel live-panel">
    <div className="live-row">
      <RefreshCw size={22}/>
      <div className="grow">
        <strong>Desktop update download</strong>
        <small>Signed Stable release</small>
      </div>
      <span className={`live-chip ${ready ? 'ok' : ''}`}>
        {ready ? 'Downloaded' :
         downloading ? 'Downloading' :
         checking ? 'Checking' :
         download?.status === 'error' ?
          'Download unavailable' : 'Pending'}
      </span>
    </div>

    {downloading && <>
      <div className="live-meter-label">
        <span>Downloading update</span>
        <b>{percent.toFixed(1)}%</b>
      </div>
      <div className="worker-resource-meter live-meter"
        role="progressbar"
        aria-label="Desktop update download"
        aria-valuemin={0}
        aria-valuemax={100}
        aria-valuenow={percent}>
        <span style={{width:`${percent}%`}}/>
      </div>
      <p>{((download?.downloaded || 0)/1048576).toFixed(2)}
        {' / '}
        {((download?.total || 0)/1048576).toFixed(2)} MiB
      </p>
    </>}

    {ready && <>
      <p>
        <ShieldCheck size={17}
          style={{verticalAlign:'middle',marginRight:6}}/>
        Desktop {download?.version} is ready to install.
        Signature and checksum verified.
      </p>

      <div className="desktop-update-actions">
        <button className="live-action action-primary"
          disabled={installing}
          onClick={()=>void installNow()}>
          <RefreshCw size={16}/>
          {installing ? 'Preparing update…' : 'Restart & install'}
        </button>

        <button className="live-action"
          disabled={installing}
          onClick={()=>setDeferred(true)}>
          Install on next launch
        </button>
      </div>

      <p role="status">
        {deferred
          ? 'Update saved. It will install when you next launch Inferion Desktop.'
          : 'The Worker will continue running during the Desktop update.'}
      </p>
    </>}

    {download?.status === 'installing' &&
      <p role="status">Preparing to restart Desktop…</p>}

    {!ready && !downloading && !checking && available &&
      <button className="live-action action-primary"
        onClick={()=>void request()}>
        Download update
      </button>}

    {download?.error &&
      <p className="live-error">{download.error}</p>}

    {message && <p role="status">{message}</p>}

  </section>
}


export function UpdatesView({
  updates, worker,
}: {
  updates?: StableUpdates
  worker?: WorkerVersion
}) {

  const [message,setMessage] = useState('')
  const [requesting,setRequesting] = useState(false)

  const check = async () => {

    setRequesting(true)

    try {

      const accepted = await Call.ByName(
        'main.DesktopService.CheckForUpdates'
      ) as boolean

      setMessage(accepted
        ? 'Release check requested.'
        : 'A check is running or was completed recently.')

    } catch {

      setMessage('Native release check unavailable.')

    } finally {

      setRequesting(false)
    }
  }

  return <div className="live-stack">
    <section className="worker-panel live-panel">
      <div className="live-row">
        <ShieldCheck size={26}/>
        <div className="grow">
          <strong>Software updates</strong>
          <small>Verified production releases</small>
        </div>
        <button className="live-action"
          disabled={requesting || updates?.checking}
          onClick={()=>void check()}>
          <RefreshCw size={14} style={{
            verticalAlign:'middle',marginRight:6
          }}/>
          {updates?.checking ? 'Checking…' : 'Check for updates'}
        </button>
      </div>
      <KV label="Release channel" value="STABLE"/>
      <KV label="Automatic checks" value="Every 5 minutes"/>
      <KV label="Last check" value={when(updates?.checked_at)}/>
      {message && <p role="status">{message}</p>}
    </section>

    <ReleaseCard component="Worker"
      version={worker?.version}
      sequence={worker?.release_sequence}
      release={updates?.worker}/>

    <ReleaseCard component="Desktop"
      version={updates?.desktop_version}
      sequence={updates?.desktop_sequence}
      release={updates?.desktop}/>

    <DesktopDownloadPanel
      download={updates?.download}
      available={newerRelease(
        updates?.desktop,
        updates?.desktop_sequence,
      )}
    />

    <p className="live-footnote">
      Release discovery verifies signed manifests.
      Checking for updates does not interrupt inference.
    </p>
  </div>
}
