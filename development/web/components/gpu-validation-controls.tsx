'use client'

import { useEffect, useState } from 'react'

type Adapter = { worker_id: string; hostname: string; gpu_uuid: string; gpu: string; backend: string }
type Info = { enabled: boolean; suite?: { suite_id: string; version: string }; workers: Adapter[] }
type Result = {
  outcome: 'PASS' | 'FAIL' | 'SKIP'; gpu_executed: boolean; adapter: string; actual_luid: string; driver: string;
  backend: string; os: string; started_at: string; finished_at: string; duration_ms: number;
  executed: number; passed: number; failed: number; skipped: number; exit_code: number; reason: string;
  suite: { version: string; source_commit: string; sha256: string }; checks: { id: string; outcome: string }[];
}
type Job = { id: string; type: string; worker_id: string; status: string; result?: { gpu_validation?: Result; error?: string } }
const active = (status: string) => ['queued', 'dispatched', 'running'].includes(status)

export default function GPUValidationControls({ workerID, csrf }: { workerID: string; csrf: string }) {
  const [info, setInfo] = useState<Info | null>(null)
  const [jobs, setJobs] = useState<Job[]>([])
  const [gpu, setGPU] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [refresh, setRefresh] = useState(0)
  const [expandedJob, setExpandedJob] = useState<string | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    let timer: ReturnType<typeof setTimeout>
    let mounted = true
    async function load() {
      try {
        const options = { cache: 'no-store' as const, credentials: 'same-origin' as const, signal: controller.signal }
        const responses = await Promise.all([
          fetch('/api/web/admin/gpu-validation', options), fetch('/api/web/admin/gpu-validation/jobs?type=gpu_validation', options),
        ])
        if (responses.some(r => r.status === 401)) { location.assign('/login'); return }
        if (responses.some(r => !r.ok)) throw Error('GPU validation service unavailable')
        const [nextInfo, nextJobs] = await Promise.all(responses.map(r => r.json())) as [Info, Job[]]
        if (mounted) { setInfo(nextInfo); setJobs(nextJobs.filter(j => j.type === 'gpu_validation')); setError('') }
      } catch (e) {
        if (mounted) { setInfo(null); setError(e instanceof Error ? e.message : 'Request failed') }
      } finally {
        if (mounted) timer = setTimeout(load, 3000)
      }
    }
    void load()
    return () => { mounted = false; controller.abort(); clearTimeout(timer) }
  }, [refresh])

  const adapters = info?.workers.filter(w => w.worker_id === workerID) ?? []
  const selected = adapters.find(a => a.gpu_uuid === gpu) ?? adapters[0]
  const history = jobs.filter(j => j.worker_id === workerID)
  const occupied = history.some(j => active(j.status))
  const expanded = history.find(j => j.id === expandedJob)
  const detail = expanded?.result?.gpu_validation

  async function action(jobID?: string) {
    if (busy || (!jobID && (!selected || !info?.suite))) return
    setBusy(true); setError('')
    try {
      const response = await fetch(jobID ? `/api/web/admin/gpu-validation/${encodeURIComponent(jobID)}/cancel` : '/api/web/admin/gpu-validation', {
        method: 'POST', cache: 'no-store', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-Inferion-CSRF': csrf },
        body: jobID ? '{}' : JSON.stringify({ worker_id: workerID, gpu_uuid: selected?.gpu_uuid, suite_id: info?.suite?.suite_id }),
      })
      if (response.status === 401) { location.assign('/login'); return }
      const value = await response.json()
      if (!response.ok) throw Error(value.error || 'Validation request failed')
      setRefresh(n => n + 1)
    } catch (e) { setError(e instanceof Error ? e.message : 'Request failed') }
    finally { setBusy(false) }
  }

  return <div>
    <h3>GPU validation</h3>
    <p>Short, windowless D3D12 test for NVIDIA on Windows. Vulkan validation is pending. A skipped test does not approve GPU execution.</p>
    {error && <p className="web-auth-error" role="alert">{error}</p>}
    {!info ? <p>Waiting for validation service.</p> : !info.enabled ? <p>GPU validation is disabled or its approved suite is unavailable.</p> : <>
      {!workerID ? <p>Select a Worker above.</p> : !adapters.length ? <p>This Worker is unavailable or does not advertise the matching validation suite and GPU identity.</p> : <fieldset className="live-form" disabled={busy || occupied}>
        <legend>D3D12 smoke test · {info.suite?.version}</legend>
        <label>GPU<select value={selected?.gpu_uuid ?? ''} onChange={e => setGPU(e.target.value)}>{adapters.map(a => <option key={a.gpu_uuid} value={a.gpu_uuid}>{a.gpu}</option>)}</select></label>
        <button className="primary-button" type="button" onClick={() => void action()}>Run GPU validation</button>
        <span>Up to 15 seconds for the suite, plus identity checks and cleanup. The Worker is reserved while it runs.</span>
      </fieldset>}
    </>}
    {workerID && <div className="table-wrap"><table className="data-table"><thead><tr>{['Job', 'Job state', 'Test result', 'Checks', 'Duration', 'Details'].map(h => <th key={h}>{h}</th>)}</tr></thead><tbody>
      {history.map(j => { const r = j.result?.gpu_validation; return <tr key={j.id}>
        <td>{j.id.slice(0, 12)}</td><td>{j.status}{active(j.status) && <button className="outline-button" type="button" disabled={busy} onClick={() => void action(j.id)}>Cancel validation</button>}</td>
        <td>{r ? <><strong>{r.outcome}</strong>{!r.gpu_executed && <div>GPU execution not approved</div>}</> : '—'}</td>
        <td>{r ? `${r.passed} passed · ${r.failed} failed · ${r.skipped} skipped` : '—'}</td><td>{r ? `${r.duration_ms} ms` : '—'}</td>
        <td>{r && <button className="outline-button" type="button" aria-expanded={expandedJob === j.id} onClick={() => setExpandedJob(expandedJob === j.id ? null : j.id)}>Identity and checks</button>}</td>
      </tr> })}
    </tbody></table>{history.length === 0 && <p>No GPU validations recorded for this Worker.</p>}</div>}
    {detail && expanded && <div aria-label="Validation details"><h4>Validation details</h4><dl className="gpu-validation-details">
      <dt>Job / Worker</dt><dd>{expanded.id} / {expanded.worker_id}</dd><dt>Adapter / LUID</dt><dd>{detail.adapter || 'Not identified'} / {detail.actual_luid || '—'}</dd>
      <dt>Backend / system / driver</dt><dd>{detail.backend} / {detail.os} / {detail.driver || '—'}</dd><dt>Started / finished</dt><dd>{detail.started_at} / {detail.finished_at}</dd>
      <dt>Suite / commit / SHA256</dt><dd>{detail.suite.version} / {detail.suite.source_commit} / {detail.suite.sha256}</dd>
      <dt>Exit / reason</dt><dd>{detail.exit_code} / {detail.reason}</dd><dt>Checks</dt><dd>{detail.checks.map(c => `${c.id}: ${c.outcome}`).join(' · ')}</dd>
    </dl></div>}
  </div>
}
