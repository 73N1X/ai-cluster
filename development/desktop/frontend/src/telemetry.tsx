import {useState, type ReactNode} from 'react'
import {Activity, Cpu, Gauge, HardDrive, Network, Zap} from 'lucide-react'
import './telemetry.css'

type Sensors = {
  measured_at?: string
  source?: string
  temperature_c?: number
  hotspot_c?: number
  utilization_pct?: number
  power_w?: number
  power_scope?: string
  power_source?: string
  memory_used_mb?: number
  memory_total_mb?: number
  core_clock_mhz?: number
}

export type TelemetryGPU = {
  name: string
  vendor: string
  backend: string
  uuid?: string
  vram_total_mb: number
  vram_free_mb: number
  sensors?: Sensors
}

type System = {
  measured_at?: string
  cpu_load_pct?: number
  ram_used_mb?: number
  ram_total_mb?: number
  physical_receive_bytes_per_second?: number
  physical_transmit_bytes_per_second?: number
  gpu_activity?: {
    measured_at?: string
    attribution_available?: boolean
    external_busy_pct?: number
    worker_busy_pct?: number
  }
}

type Sample = {
  sequence: number
  completed_at: string
  model_id?: string
  input_tokens: number
  output_tokens: number
  prefill_tokens_per_second: number
  decode_tokens_per_second: number
  generation_ms: number
  runtime_duration_ms: number
  context_tokens: number
}

type UsageTotals = {
  started_at: string
  runtime_completions: number
  input_tokens: number
  output_tokens: number
  total_tokens: number
  runtime_duration_ms: number
}

type Usage = {
  lifetime?: UsageTotals
  persistence_status?: string
  last_saved_at?: string
  scope: string
  started_at: string
  measured_at: string
  runtime_completions: number
  input_tokens: number
  output_tokens: number
  total_tokens: number
  runtime_duration_ms: number
  recent?: Sample[] | null
}

export type TelemetryHardware = {
  gpus: TelemetryGPU[] | null
  system?: System
  compute?: {
    disk_free_mb?: number
    disk_total_mb?: number
  }
  inference_usage?: Usage
}

type Tab = 'Resources' | 'Inference' | 'Statistics'

const number = (v?: number, digits = 0) =>
  v == null || !Number.isFinite(v)
    ? '—'
    : v.toLocaleString(undefined, {
        maximumFractionDigits: digits,
      })

const format = (v: number | undefined, unit: string, digits = 1) =>
  v == null || !Number.isFinite(v)
    ? '—'
    : `${number(v, digits)} ${unit}`

const gib = (mb?: number) =>
  mb == null ? '—' : format(mb / 1024, 'GiB', 2)

const fresh = (stamp?: string, maxAge = 10000) => {
  if (!stamp) return false
  const age = Date.now() - Date.parse(stamp)
  return Number.isFinite(age) && age >= 0 && age <= maxAge
}

const timestamp = (value?: string) =>
  value && Number.isFinite(Date.parse(value))
    ? new Date(value).toLocaleString()
    : '—'

const duration = (ms?: number) =>
  ms == null ? '—' : format(ms / 1000, 's', 2)

function Panel({
  title, detail, children,
}: {
  title: string
  detail?: string
  children: ReactNode
}) {
  return (
    <section className="worker-panel live-panel">
      <div className="worker-panel-heading">
        <div>
          <h3>{title}</h3>
          {detail && <p>{detail}</p>}
        </div>
      </div>
      {children}
    </section>
  )
}

function Metric({
  label, value, detail, icon,
}: {
  label: string
  value: string
  detail: string
  icon?: ReactNode
}) {
  return (
    <div className="worker-metric">
      <div className="worker-metric-head">
        <span>{label}</span>
        {icon}
      </div>
      <strong>{value}</strong>
      <span className="worker-metric-detail">{detail}</span>
    </div>
  )
}

function KV({label, value}: {label: string; value: string}) {
  return (
    <div className="live-kv">
      <span>{label}</span>
      <b>{value}</b>
    </div>
  )
}

function Meter({
  label, used, total,
}: {
  label: string
  used?: number
  total?: number
}) {
  const valid = used != null && total != null &&
    Number.isFinite(used) && Number.isFinite(total) &&
    total > 0 && used >= 0 && used <= total

  return (
    <div className="telemetry-meter">
      <div className="live-meter-label">
        <span>{label}</span>
        <b>{valid ? `${gib(used)} / ${gib(total)}` : '—'}</b>
      </div>
      {valid && (
        <div className="worker-resource-meter live-meter">
          <span style={{width: `${100 * used! / total!}%`}}/>
        </div>
      )}
    </div>
  )
}

function GPUResource({gpu}: {gpu: TelemetryGPU}) {
  const sensors = fresh(gpu.sensors?.measured_at)
    ? gpu.sensors
    : undefined

  return (
    <Panel title={gpu.name} detail={`${gpu.vendor} · ${gpu.backend}`}>
      <div className="telemetry-device-grid">
        <div>
          <small>GPU load</small>
          <strong>{format(sensors?.utilization_pct, '%')}</strong>
        </div>
        <div>
          <small>Temperature</small>
          <strong>{format(sensors?.temperature_c, '°C')}</strong>
        </div>
        <div>
          <small>Hotspot</small>
          <strong>{format(sensors?.hotspot_c, '°C')}</strong>
        </div>
        <div>
          <small>{sensors?.power_scope === 'asic'
            ? 'ASIC power'
            : 'Reported power'}</small>
          <strong>{format(sensors?.power_w, 'W')}</strong>
        </div>
      </div>

      {sensors?.memory_total_mb != null &&
        sensors?.memory_total_mb > 0 &&
        sensors?.memory_used_mb != null &&
        sensors.memory_used_mb >= 0 &&
        sensors.memory_used_mb <= sensors.memory_total_mb
        ? <Meter
            label="Reported VRAM usage"
            used={sensors.memory_used_mb}
            total={sensors.memory_total_mb}
          />
        : <KV label="Reported VRAM used"
            value={sensors?.memory_used_mb != null &&
              sensors.memory_used_mb >= 0
                ? gib(sensors.memory_used_mb)
                : '—'}/>
      }

      <KV label="Available GPU memory budget" value={gib(gpu.vram_free_mb)}/>
      <KV label="GPU clock" value={format(sensors?.core_clock_mhz, 'MHz', 0)}/>
      <KV label="Live provider" value={sensors?.source || 'Not available'}/>
      {sensors?.power_source &&
        <KV label="Power provider" value={sensors.power_source}/>}
      <KV label="Sensor sample" value={timestamp(sensors?.measured_at)}/>
    </Panel>
  )
}

function Resources({
  hardware, available, latency,
}: {
  hardware: TelemetryHardware
  available?: boolean
  latency?: number
}) {
  const sys = fresh(hardware.system?.measured_at)
    ? hardware.system
    : undefined

  const ramFree =
    sys?.ram_total_mb != null &&
    sys.ram_used_mb != null &&
    sys.ram_used_mb <= sys.ram_total_mb
      ? sys.ram_total_mb - sys.ram_used_mb
      : undefined

  const activity = fresh(sys?.gpu_activity?.measured_at) &&
    sys?.gpu_activity?.attribution_available
      ? sys.gpu_activity
      : undefined

  const gpus = hardware.gpus ?? []

  return (
    <>
      <div className="worker-metrics">
        <Metric label="CPU LOAD"
          value={format(sys?.cpu_load_pct, '%')}
          detail="System utilization" icon={<Cpu size={18}/>}/>

        <Metric label="RAM AVAILABLE"
          value={gib(ramFree)}
          detail={`${gib(sys?.ram_total_mb)} total`}
          icon={<Activity size={18}/>}/>

        <Metric label="MODEL STORAGE"
          value={gib(hardware.compute?.disk_free_mb)}
          detail="Reported free space"
          icon={<HardDrive size={18}/>}/>

        <Metric label="MASTER LATENCY"
          value={latency != null && latency >= 0 ? format(latency, 'ms', 0) : '—'}
          detail="Heartbeat response" icon={<Gauge size={18}/>}/>
      </div>

      <div className="live-stack">
        <div className="live-section-title">Graphics devices</div>

        {gpus.length
          ? gpus.map((gpu, index) =>
              <GPUResource
                key={`${gpu.uuid ?? gpu.name}-${index}`}
                gpu={gpu}
              />)
          : <p className="live-muted">No fresh GPU inventory.</p>}

        <div className="live-grid">
          <Panel title="Worker resources" detail="Local availability">
            <KV label="Accepting work"
              value={available == null ? '—' : available ? 'Yes' : 'No'}/>
            <KV label="External GPU activity"
              value={format(activity?.external_busy_pct, '%')}/>
            <KV label="Worker GPU activity"
              value={format(activity?.worker_busy_pct, '%')}/>
            <Meter label="System RAM"
              used={sys?.ram_used_mb} total={sys?.ram_total_mb}/>
          </Panel>

          <Panel title="Network & storage">
            <KV label="Physical download"
              value={format(sys?.physical_receive_bytes_per_second == null
                ? undefined
                : sys.physical_receive_bytes_per_second / 1000000, 'MB/s', 2)}/>
            <KV label="Physical upload"
              value={format(sys?.physical_transmit_bytes_per_second == null
                ? undefined
                : sys.physical_transmit_bytes_per_second / 1000000, 'MB/s', 2)}/>
            <KV label="Storage free" value={gib(hardware.compute?.disk_free_mb)}/>
            <KV label="Storage total" value={gib(hardware.compute?.disk_total_mb)}/>
          </Panel>
        </div>
      </div>
    </>
  )
}

function ThroughputChart({samples}: {samples: Sample[]}) {
  const max = Math.max(1, ...samples.map(s => s.decode_tokens_per_second))

  return (
    <Panel title="Generation throughput"
      detail="Most recent validated runtime completions">

      {samples.length === 0
        ? <p>No completed inference samples in this session.</p>
        : <>
            <div className="telemetry-chart"
              role="img"
              aria-label="Decode tokens per second by completed execution">
              {samples.map(sample => (
                <div className="telemetry-chart-column"
                  key={sample.sequence}>
                  <div
                    className="telemetry-chart-bar"
                    title={`Execution ${sample.sequence}: ${number(sample.decode_tokens_per_second, 2)} tok/s`}
                    style={{
                      height: `${100 * sample.decode_tokens_per_second / max}%`,
                    }}
                  />
                </div>
              ))}
            </div>

            <div className="telemetry-chart-axis">
              <span>#{samples[0].sequence}</span>
              <span>Peak: {format(max === 1
                ? Math.max(...samples.map(s => s.decode_tokens_per_second))
                : max, 'tok/s', 2)}</span>
              <span>#{samples[samples.length - 1].sequence}</span>
            </div>
          </>}
    </Panel>
  )
}

function Inference({usage}: {usage: Usage}) {
  const samples = usage.recent ?? []
  const last = samples[samples.length - 1]

  return (
    <>
      <div className="worker-metrics">
        <Metric label="DECODE SPEED"
          value={format(last?.decode_tokens_per_second, 'tok/s', 2)}
          detail="Latest completed execution"
          icon={<Zap size={18}/>}/>

        <Metric label="PREFILL SPEED"
          value={format(last?.prefill_tokens_per_second, 'tok/s', 2)}
          detail="Latest completed execution"
          icon={<Gauge size={18}/>}/>

        <Metric label="INPUT TOKENS"
          value={number(last?.input_tokens)}
          detail="Latest completed execution"/>

        <Metric label="OUTPUT TOKENS"
          value={number(last?.output_tokens)}
          detail="Latest completed execution"/>
      </div>

      <div className="live-stack">
        <ThroughputChart samples={samples}/>

        <Panel title="Latest inference">
          {last ? <>
            <KV label="Model" value={last.model_id || '—'}/>
            <KV label="Completed at" value={timestamp(last.completed_at)}/>
            <KV label="Generation duration" value={duration(last.generation_ms)}/>
            <KV label="Runtime request duration" value={duration(last.runtime_duration_ms)}/>
            <KV label="Tokens reported / context limit"
              value={`${number(last.input_tokens + last.output_tokens)} / ${number(last.context_tokens)}`}/>
          </> : <p>Waiting for a validated inference result.</p>}
        </Panel>

        <Panel title="Recent executions" detail="Runtime results, not Master job history">
          {[...samples].reverse().map(sample =>
            <div className="live-row" key={sample.sequence}>
              <Zap size={18}/>
              <div className="grow">
                <strong>{sample.model_id || 'Inference'}</strong>
                <small>
                  {timestamp(sample.completed_at)} · {number(sample.input_tokens)} input · {number(sample.output_tokens)} output
                </small>
              </div>
              <span className="live-chip">
                {format(sample.decode_tokens_per_second, 'tok/s', 2)}
              </span>
            </div>
          )}
          {!samples.length && <p>No results recorded yet.</p>}
        </Panel>
      </div>
    </>
  )
}

function Statistics({usage}: {usage: Usage}) {
  const inputShare = usage.total_tokens > 0
    ? 100 * usage.input_tokens / usage.total_tokens
    : 0

  return (
    <>
      <div className="worker-metrics">
        <Metric label="TOTAL TOKENS"
          value={number(usage.total_tokens)}
          detail="Worker session" icon={<Activity size={18}/>}/>

        <Metric label="INPUT TOKENS"
          value={number(usage.input_tokens)}
          detail="Validated runtime usage"/>

        <Metric label="OUTPUT TOKENS"
          value={number(usage.output_tokens)}
          detail="Validated runtime usage"/>

        <Metric label="COMPLETIONS"
          value={number(usage.runtime_completions)}
          detail="Local runtime executions" icon={<Zap size={18}/>}/>
      </div>

      <div className="live-stack">
        <Panel title="Token distribution" detail="Current Worker process">
          <div className="telemetry-distribution">
            {usage.total_tokens > 0 && <>
              <span style={{width: `${inputShare}%`}}/>
              <span style={{width: `${100 - inputShare}%`}}/>
            </>}
          </div>
          <KV label="Input tokens" value={number(usage.input_tokens)}/>
          <KV label="Output tokens" value={number(usage.output_tokens)}/>
        </Panel>

        <Panel title="Session activity">
          <KV label="Accounting started" value={timestamp(usage.started_at)}/>
          <KV label="Runtime execution time"
            value={format(usage.runtime_duration_ms / 3600000, 'hours', 3)}/>
          <KV label="Validated completions"
            value={number(usage.runtime_completions)}/>
          <KV label="Scope" value="Current Worker process"/>
        </Panel>
      </div>

      <div className="live-stack">
        <Panel title="Lifetime usage"
          detail="Accumulated local inference since accounting was initialized">

          {usage.lifetime ? <>
            <div className="telemetry-device-grid">
              <div>
                <small>Total tokens</small>
                <strong>{number(usage.lifetime.total_tokens)}</strong>
              </div>
              <div>
                <small>Input tokens</small>
                <strong>{number(usage.lifetime.input_tokens)}</strong>
              </div>
              <div>
                <small>Output tokens</small>
                <strong>{number(usage.lifetime.output_tokens)}</strong>
              </div>
              <div>
                <small>Executions</small>
                <strong>{number(usage.lifetime.runtime_completions)}</strong>
              </div>
            </div>

            <KV label="Accounting started"
              value={timestamp(usage.lifetime.started_at)}/>

            <KV label="Runtime execution time"
              value={format(
                usage.lifetime.runtime_duration_ms / 3600000,
                'hours', 3
              )}/>
          </> : <p>Persistent statistics are unavailable.</p>}

          <KV label="Last saved"
            value={timestamp(usage.last_saved_at)}/>

          <KV label="Storage status" value={
            ({
              ready: 'Ready / up to date',
              pending: 'Pending save',
              read_error: 'Existing statistics unreadable',
              write_error: 'Unable to save statistics',
              invalid_totals: 'Counter validation failed',
              identity_unavailable: 'Worker identity unavailable',
              session_only: 'Session only',
            } as Record<string, string>)[
              usage.persistence_status ?? 'session_only'
            ] ?? 'Unknown'
          }/>

          <p className="live-footnote">
            Pending measurements may be lost if the Worker is terminated
            before the next successful save.
          </p>
        </Panel>
      </div>

      <p className="live-footnote">
        Excludes explicit inference benchmarks. Runtime completions are
        not confirmed cluster jobs or billing records. Parallel execution
        durations are summed, not wall-clock uptime.
      </p>
    </>
  )
}

export function TelemetryView({
  hardware, available, latency,
}: {
  hardware?: TelemetryHardware
  available?: boolean
  latency?: number
}) {
  const [tab, setTab] = useState<Tab>('Resources')
  const tabs: Tab[] = ['Resources', 'Inference', 'Statistics']

  const usage = fresh(hardware?.inference_usage?.measured_at)
    ? hardware?.inference_usage
    : undefined

  return (
    <div className="telemetry-view">
      <p className="telemetry-description">
        Local resources, inference performance and Worker activity.
      </p>

      <div className="telemetry-tabs" role="group"
        aria-label="Telemetry section">
        {tabs.map(item =>
          <button type="button" key={item}
            aria-pressed={tab === item}
            className={tab === item ? 'active' : ''}
            onClick={() => setTab(item)}>
            {item}
          </button>
        )}
      </div>

      {!hardware
        ? <Panel title="Worker unavailable">
            <p>Waiting for authenticated local IPC.</p>
          </Panel>
        : tab === 'Resources'
          ? <Resources hardware={hardware}
              available={available} latency={latency}/>
          : usage
            ? tab === 'Inference'
              ? <Inference usage={usage}/>
              : <Statistics usage={usage}/>
            : <Panel title="Inference telemetry unavailable">
                <p>Waiting for a fresh snapshot from a compatible Worker.</p>
              </Panel>
      }

      <div className="telemetry-local-note">
        <Network size={15}/>
        Local IPC · Read only
      </div>
    </div>
  )
}
