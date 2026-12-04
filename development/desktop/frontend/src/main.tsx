
import {
  UnifiedDownloadsView,
  UnifiedDownloadIndicator,
  useUnifiedDownloads
} from './unified-downloads'
import {
  Play as WorkerStartIcon,
  Pause as WorkerPauseIcon,
  PlayCircle as WorkerResumeIcon,
  RefreshCw as WorkerRestartIcon,
  Square as WorkerStopIcon,
  XCircle as WorkerCancelIcon,
  Gamepad2 as WorkerGamingIcon,
} from 'lucide-react'
import {RefreshCw as UpdateIcon} from 'lucide-react'
import {UpdatesView,newerRelease,type StableUpdates} from './updates'
import {TelemetryView, type TelemetryHardware} from './telemetry'
import React, {useEffect,useState} from 'react'
import {createRoot} from 'react-dom/client'
import {Call} from '@wailsio/runtime'
import {Activity, Box, Cpu, Gauge, HardDrive, History, Home, Network, Settings2, ShieldCheck, SquareTerminal, Zap} from 'lucide-react'
import './styles.css'
import './brand.css'


type GPUSensors={
 source:string;
 measured_at:string;
 temperature_c?:number;
 hotspot_c?:number;
 utilization_pct?:number;
 memory_utilization_pct?:number;
 memory_used_mb?:number;
 memory_total_mb?:number;
 power_w?:number;
 core_clock_mhz?:number;
 memory_clock_mhz?:number;
 fan_pct?:number;
 fan_rpm?:number;
}

type NetworkInterfaceSensors={
 id:string;
 name:string;
 physical:boolean;
 receive_bytes_per_second?:number;
 transmit_bytes_per_second?:number;
 receive_link_bps?:number;
 transmit_link_bps?:number;
}
type GPUActivity={
 source:string;
 measured_at:string;
 external_busy_pct?:number;
 worker_busy_pct?:number;
 external_processes:number;
 attribution_available:boolean;
}

type ResourcePolicy={
 gaming_protection:boolean;
 battery_protection:boolean;
 thermal_protection:boolean;
 external_gpu_protection:boolean;
 external_gpu_threshold:number;
 thermal_high:number;
 thermal_low:number;
 hotspot_high:number;
 hotspot_low:number;
 recovery_seconds:number;
}

type SystemSensors={
 gpu_activity?:GPUActivity;

 network_interfaces?:NetworkInterfaceSensors[];
 physical_receive_bytes_per_second?:number;
 physical_transmit_bytes_per_second?:number;

 source:string;
 measured_at:string;
 cpu_load_pct?:number;
 ram_used_mb?:number;
 ram_total_mb?:number;
 battery_present?:boolean;
 battery_pct?:number;
 on_ac_power?:boolean;
}

type GPU={sensors?:GPUSensors;name:string;vendor:string;backend:string;vram_total_mb:number;vram_free_mb:number;uuid?:string;driver_version?:string;compute_capability?:string}
type Model={id:string;revision:string;installed:boolean;verified:boolean;total_bytes:number}
type Engine={state:string;backend:string;gpu_uuid:string;runtime_id:string;model_id:string;context_tokens:number;completed_requests:number;reused_requests:number}
type Compute={runtime_ready:boolean;cuda_initialized:boolean;vulkan_initialized:boolean;runtime_recovery_pending:boolean;model_recovery_pending:boolean;disk_free_mb?:number;disk_total_mb?:number;measured_at?:string;models:Model[]|null;engines:Engine[]|null}
type Availability={
 accepting:boolean;
 state:string;
 active:number;
 blocks:{reason:string;since:string}[]|null;
 drain_pending:boolean;
 drain_error?:string;
 drain_completed_at?:string;
}
type Preferences={
 start_with_windows:boolean;
 start_worker_automatically:boolean;
 start_in_tray:boolean;
 minimize_to_tray:boolean;
 close_to_tray:boolean;
}
type Transfer={
 id:string;
 kind:string;
 name:string;
 state:string;
 received_bytes:number;
 total_bytes:number;
 bytes_per_second?:number;
 eta_seconds?:number;
 started_at:string;
 updated_at:string;
 finished_at?:string;
}

type OperationEvent={
 at:string;
 category:string;
 level:string;
 message:string;
}

type Operations={
 transfers:Transfer[];
 events:OperationEvent[];
 measured_at:string;
}

type Snapshot={operations?:Operations;availability?:Availability;management_supported?:boolean;protocol:{master:string;channel:string;ipc_version:number;protocol_version:number;worker_version:string};version:{version:string;release_sequence:string;channel:string};status:{registered:boolean;available:boolean;connected:boolean;latency_ms:number;heartbeat_at?:string};connection:{http_master:boolean;control_websocket:boolean;private_network:boolean;inference_ready:boolean;address?:string;updated_at?:string};hardware:{gpus:GPU[]|null;compute?:Compute;system?:SystemSensors}}
type State={updates?:StableUpdates;preferences:Preferences;preferences_error?:string;stop_requested:boolean;intent_error?:string;master:string;channel:string;ipc_connected:boolean;error?:string;snapshot?:Snapshot;checked_at:string;launch_message?:string;enrollment_required?:boolean}
const nav=[{label:'Overview',icon:Home},{label:'GPU devices',icon:Cpu},{label:'Telemetry',icon:Activity},{label:'Models & runtimes',icon:Box},{label:'Inference jobs',icon:Zap},{label:'Downloads',icon:HardDrive},{label:'Activity',icon:History},{label:'Logs',icon:SquareTerminal},{label:'Updates',icon:UpdateIcon},{label:'Settings',icon:Settings2}] as const
type Section=typeof nav[number]['label']
const gib=(v?:number)=>v==null?'—':(v/1024).toFixed(2)+' GiB'
const when=(v?:string)=>v?new Date(v).toLocaleString():'—'
const yes=(v:boolean|undefined)=>v===undefined?'—':v?'Yes':'No'
const Chip=({value,text}:{value?:boolean;text:string})=><span className={`live-chip ${value===true?'ok':value===false?'warn':''}`}>{text}</span>
const Metric=({label,value,detail,icon:Icon}:{label:string;value:string;detail:string;icon:typeof Activity})=><div className="worker-metric"><div className="worker-metric-head"><span>{label}</span><Icon size={15}/></div><strong>{value}</strong><span className="worker-metric-detail">{detail}</span></div>
const Panel=({title,detail,children}:{title:string;detail?:string;children:React.ReactNode})=><section className="worker-panel live-panel"><div className="worker-panel-heading"><div><h3>{title}</h3>{detail&&<p>{detail}</p>}</div></div>{children}</section>
const KV=({label,value}:{label:string;value:string})=><div className="live-kv"><span>{label}</span><b>{value}</b></div>

const measurement=(value:number|undefined,unit:string,digits=0)=>
 value==null||!Number.isFinite(value)?'—':`${value.toFixed(digits)}${unit}`

function SensorMeter({label,value,detail}:{
 label:string;
 value?:number;
 detail?:string;
}){
 const valid=value!=null&&Number.isFinite(value)
 return <div className="sensor-meter">
  <div className="live-meter-label">
   <span>{label}</span>
   <b>{detail||measurement(value,'%')}</b>
  </div>
  <div className="worker-resource-meter live-meter">
   <span style={{width:`${valid?Math.max(0,Math.min(100,value!)):0}%`}}/>
  </div>
 </div>
}

function GPUCard({gpu}:{gpu:GPU}){

 const sensor=gpu.sensors
 const total=sensor?.memory_total_mb
 const used=sensor?.memory_used_mb

 const memoryPct=total!=null&&total>0&&used!=null
  ?100*used/total:undefined

 return <section className="worker-panel live-panel live-gpu">

  <div className="live-row">
   <Cpu size={23}/>
   <div className="grow">
    <h3>{gpu.name}</h3>
    <small>{gpu.vendor} · {gpu.backend}</small>
   </div>
   <Chip text={sensor?.source||gpu.backend}/>
  </div>

  <SensorMeter
   label="GPU utilization"
   value={sensor?.utilization_pct}
  />

  <SensorMeter
   label="Physical VRAM used"
   value={memoryPct}
   detail={used!=null?(total!=null?`${gib(used)} / ${gib(total)}`:gib(used)):'Not available'}
  />

  <div className="sensor-grid">
   <div><span>GPU temperature</span><strong>{measurement(sensor?.temperature_c,' °C')}</strong></div>
   <div><span>Board power</span><strong>{measurement(sensor?.power_w,' W',1)}</strong></div>
   <div><span>Core clock</span><strong>{measurement(sensor?.core_clock_mhz,' MHz')}</strong></div>
   <div><span>Memory clock</span><strong>{measurement(sensor?.memory_clock_mhz,' MHz')}</strong></div>
   <div><span>Fan speed</span><strong>{sensor?.fan_rpm!=null?measurement(sensor.fan_rpm,' RPM'):measurement(sensor?.fan_pct,'%')}</strong></div>
   <div><span>GPU hotspot</span><strong>{measurement(sensor?.hotspot_c,' °C')}</strong></div>
   <div><span>Memory activity</span><strong>{measurement(sensor?.memory_utilization_pct,'%')}</strong></div>
  </div>

  <KV label="Scheduler memory available" value={gib(gpu.vram_free_mb)}/>
  <KV label="Detected memory capacity" value={gib(gpu.vram_total_mb)}/>
  <KV label="Driver" value={gpu.driver_version||'—'}/>
  <KV label="UUID" value={gpu.uuid||'—'}/>

  <p className="live-muted">
   {sensor?`Sensor source: ${sensor.source} · ${when(sensor.measured_at)}`:'Physical sensors unavailable. Scheduler memory is not physical VRAM usage.'}
  </p>

 </section>
}

const trafficRate=(value?:number)=>
 value==null||!Number.isFinite(value)
 ?'—'
 :`${(value*8/1000000).toFixed(2)} Mbps`

function SystemTelemetry({system}:{system?:SystemSensors}){

 const total=system?.ram_total_mb
 const used=system?.ram_used_mb

 return <Panel title="System resources" detail="Local Windows measurements">

  <SensorMeter label="CPU utilization" value={system?.cpu_load_pct}/>

  <SensorMeter
   label="Physical RAM used"
   value={total!=null&&total>0&&used!=null?100*used/total:undefined}
   detail={total!=null&&used!=null?`${gib(used)} / ${gib(total)}`:'Not available'}
  />

  <SensorMeter label="External GPU engine activity" value={system?.gpu_activity?.external_busy_pct}/>
  <SensorMeter label="Inferion GPU engine activity" value={system?.gpu_activity?.worker_busy_pct}/>
  <KV label="GPU activity attribution" value={system?.gpu_activity?.attribution_available?'Windows GPU Engine':'Unavailable'}/>
  <KV label="Power source" value={system?.on_ac_power===undefined?'—':system.on_ac_power?'AC power':'Battery / disconnected AC'}/>

  <KV label="Battery" value={system?.battery_present===false?'No battery':measurement(system?.battery_pct,'%')}/>

  <KV label="Physical network download" value={trafficRate(system?.physical_receive_bytes_per_second)}/>
  <KV label="Physical network upload" value={trafficRate(system?.physical_transmit_bytes_per_second)}/>

  {!!system?.network_interfaces?.length&&<details style={{margin:'12px 0'}}>
   <summary>Network interfaces</summary>
   {system.network_interfaces.map(n=><div className="live-row" key={n.id}>
    <Network size={16}/>
    <div className="grow">
     <strong>{n.name||n.id}</strong>
     <small>{n.physical?'Physical adapter':'Virtual / other adapter'}</small>
     <small>Download: {trafficRate(n.receive_bytes_per_second)}</small>
     <small>Upload: {trafficRate(n.transmit_bytes_per_second)}</small>
    </div>
   </div>)}
  </details>}

  <KV label="Last measurement" value={when(system?.measured_at)}/>

 </Panel>
}



const blockNames:Record<string,string>={
 manual_pause:'Manually paused',
 manual_gaming:'Manual Gaming Mode',
 gaming:'Gaming protection',
 external_gpu:'External GPU activity',
 thermal:'Thermal protection',
 battery:'Battery protection',
 schedule:'Outside operating schedule',
 idle_policy:'Idle policy',
 maintenance:'Maintenance',
 shutdown:'Shutdown requested'
}

const stateNames:Record<string,string>={
 available:'Available',
 computing:'Computing',
 paused:'Paused',
 draining:'Draining active jobs',
 releasing:'Releasing resources',
 drain_failed:'Resource cleanup failed',
 stopping:'Stopping',
 protected:'Protected',
 maintenance:'Maintenance'
}

type DesktopAction=(method:string,args?:unknown[])=>Promise<void>

function WorkerControls({state,onAction,pending,message}:{
 state:State;
 onAction:DesktopAction;
 pending:boolean;
 message:string;
}){
 const a=state.snapshot?.availability
 const managed=!!state.snapshot?.management_supported
 const connected=state.ipc_connected
 const stopping=a?.state==='stopping'
 const gaming=!!a?.blocks?.some(b=>b.reason==='manual_gaming')
 const paused=!!a?.blocks?.some(b=>b.reason==='manual_pause')
 const disabled=pending||!connected||!managed||stopping

 return <Panel title="Worker controls" detail="Manage local execution and resource availability">
  <div className="lifecycle-summary">
   <strong>{a?stateNames[a.state]||a.state:connected?'Connected':state.stop_requested?'Stop requested':'Unavailable'}</strong>
   <Chip value={a?.accepting} text={a?a.accepting?'Accepting jobs':'Not accepting jobs':'Availability unknown'}/>
  </div>
  <div className="lifecycle-actions lifecycle-actions-rich">
   <button className="live-action action-primary" disabled={pending||connected} onClick={()=>void onAction('StartWorker')}><WorkerStartIcon size={18} aria-hidden /><span>Start</span></button>
   <button className="live-action" disabled={disabled||paused} onClick={()=>void onAction('PauseWorker')}><WorkerPauseIcon size={18} aria-hidden /><span>Pause</span></button>
   <button className="live-action" disabled={disabled||!paused} onClick={()=>void onAction('ResumeWorker')}><WorkerResumeIcon size={18} aria-hidden /><span>Resume</span></button>
   <button className="live-action" disabled={pending||stopping} onClick={()=>void onAction('RestartWorker')}><WorkerRestartIcon size={18} aria-hidden /><span>Restart</span></button>
   <button className="live-action action-danger" disabled={pending||stopping} onClick={()=>void onAction('StopWorker')}><WorkerStopIcon size={18} aria-hidden /><span>Stop</span></button>
  </div>
  <div className="lifecycle-actions lifecycle-actions-policy">
   <button className="live-action" disabled={disabled} onClick={()=>void onAction('SetGamingMode',[!gaming])}><WorkerGamingIcon size={20} aria-hidden />
    <span>{gaming?'Disable Gaming Mode':'Enable Gaming Mode'}</span></button>
   <button className="live-action action-danger" disabled={disabled||!a?.active} onClick={()=>{
    if(window.confirm('Cancel active jobs and pause this Worker?'))void onAction('CancelActiveJobs')
   }}><WorkerCancelIcon size={18} aria-hidden /><span>Cancel active jobs</span></button>
  </div>
  <KV label="Active executions" value={a?String(a.active):'—'}/>
  <KV label="Resource release" value={a?.drain_error?'Cleanup failed':a?.drain_pending?'Pending':a?.drain_completed_at?'Cleanup confirmed':'—'}/>
  <KV label="Automatic launch policy" value={state.intent_error?'Unknown':state.stop_requested?'Stopped by user':state.preferences?.start_worker_automatically?'Allowed':'Disabled in settings'}/>
  {!!a?.blocks?.length&&<div className="lifecycle-blocks">
   {a.blocks.map(b=><div key={b.reason}><span>{blockNames[b.reason]||b.reason}</span><small>{when(b.since)}</small></div>)}
  </div>}
  {a?.drain_error&&<p className="live-error">{a.drain_error}</p>}
  {connected&&!managed&&<p className="live-muted">A compatible Worker update is required for management controls.</p>}
  {state.intent_error&&<p className="live-error">{state.intent_error}</p>}
  {pending&&<p role="status" className="live-muted">Applying request…</p>}
  {message &&
    !(connected && (
      message === 'Worker exited. Check status and logs before restarting.' ||
      message === 'Worker exited. Check local logs and retry only after any update finishes.'
    )) &&
    <p role="status" className="lifecycle-message">{message}</p>}
 </Panel>
}

const preferenceOptions:{key:keyof Preferences;title:string;description:string}[]=[
 {key:'start_with_windows',title:'Start with Windows',description:'Launch Inferion Desktop when you sign in.'},
 {key:'start_worker_automatically',title:'Start Worker automatically',description:'Start the enrolled Worker unless previously stopped.'},
 {key:'start_in_tray',title:'Start in system tray',description:'Open Desktop without displaying its main window.'},
 {key:'minimize_to_tray',title:'Minimize to system tray',description:'Hide the window when minimized.'},
 {key:'close_to_tray',title:'Close to system tray',description:'Keep Desktop running when its window is closed.'}
]

function DesktopSettings({state,pending,onAction}:{
 state:State;
 pending:boolean;
 onAction:DesktopAction;
}){
 return <Panel title="Desktop behavior" detail="Preferences are stored locally for this Windows account">
  {preferenceOptions.map(item=><label className="preference-row" key={item.key}>
   <span><strong>{item.title}</strong><small>{item.description}</small></span>
   <input type="checkbox" role="switch"
    checked={!!state.preferences?.[item.key]}
    disabled={pending||!state.preferences}
    onChange={e=>void onAction('SavePreferences',[{...state.preferences,[item.key]:e.target.checked}])}/>
  </label>)}
  {state.preferences_error&&<p className="live-error">{state.preferences_error}</p>}
  <div className="lifecycle-actions">
   <button className="live-action" disabled={pending} onClick={()=>void onAction('ExitDesktop')}>Exit Desktop</button>
   <button className="live-action action-danger" disabled={pending} onClick={()=>void onAction('ExitAll')}>Stop Worker and exit</button>
  </div>
  <p className="live-muted">Exiting Desktop alone does not stop the Worker.</p>
 </Panel>
}



function ResourcePolicySettings(){

 const [policy,setPolicy]=useState<ResourcePolicy|null>(null)
 const [message,setMessage]=useState('')
 const [saving,setSaving]=useState(false)

 React.useEffect(()=>{

  let active=true

  Call.ByName('main.DesktopService.GetResourcePolicy')
   .then(value=>{
    if(active)setPolicy(value as ResourcePolicy)
   })
   .catch(()=>{
    if(active)setMessage('Unable to load resource policy.')
   })

  return ()=>{active=false}

 },[])

 const flags:{
  key:'gaming_protection'|'battery_protection'|'thermal_protection'|'external_gpu_protection';
  title:string;
  description:string;
 }[]=[
  {
   key:'gaming_protection',
   title:'Fullscreen protection',
   description:'Pause computing during fullscreen foreground activity.'
  },
  {
   key:'external_gpu_protection',
   title:'External GPU protection',
   description:'Protect GPU resources used by other applications.'
  },
  {
   key:'thermal_protection',
   title:'Thermal protection',
   description:'Suspend processing when GPU temperature exceeds the configured threshold.'
  },
  {
   key:'battery_protection',
   title:'Battery protection',
   description:'Suspend processing when a laptop operates on battery.'
  }
 ]

 const limits:{
  key:'external_gpu_threshold'|'thermal_high'|'thermal_low'|'hotspot_high'|'hotspot_low'|'recovery_seconds';
  title:string;
  min:number;
  max:number;
  unit:string;
 }[]=[
  {key:'external_gpu_threshold',title:'External GPU load',min:10,max:95,unit:'%'},
  {key:'thermal_high',title:'GPU temperature limit',min:60,max:95,unit:'°C'},
  {key:'thermal_low',title:'GPU recovery temperature',min:40,max:90,unit:'°C'},
  {key:'hotspot_high',title:'Hotspot limit',min:70,max:110,unit:'°C'},
  {key:'hotspot_low',title:'Hotspot recovery',min:50,max:105,unit:'°C'},
  {key:'recovery_seconds',title:'Recovery cooldown',min:10,max:600,unit:'s'}
 ]

 const save=async()=>{

  if(!policy||saving)return

  setSaving(true)
  setMessage('')

  try{

   const response=await Call.ByName(
    'main.DesktopService.SaveResourcePolicy',
    policy
   )

   setMessage(String(response))

  }catch{
   setMessage('Unable to save resource policy.')
  }finally{
   setSaving(false)
  }
 }

 return <Panel title="Adaptive resource protection" detail="Give priority to applications and hardware used by you">

  {policy&&<>
   {flags.map(item=><label className="preference-row" key={item.key}>
    <span><strong>{item.title}</strong><small>{item.description}</small></span>
    <input type="checkbox" role="switch"
     checked={policy[item.key]}
     disabled={saving}
     onChange={e=>setPolicy({...policy,[item.key]:e.target.checked})}/>
   </label>)}

   {limits.map(item=><div className="preference-row" key={item.key}>
    <span><strong>{item.title}</strong><small>{policy[item.key]} {item.unit}</small></span>
    <input type="range"
     className="inferion-policy-range"
     aria-label={item.title}
     aria-valuetext={`${policy[item.key]} ${item.unit}`}
     style={{
       backgroundSize:
         `${Math.max(0, Math.min(100,
           (Number(policy[item.key]) - item.min) /
           (item.max - item.min) * 100
         ))}% 6px, 100% 6px`
     }}
     min={item.min}
     max={item.max}
     step={1}
     disabled={saving}
     value={policy[item.key]}
     onChange={e=>setPolicy({...policy,[item.key]:Number(e.target.value)})}/>
   </div>)}

   <div className="lifecycle-actions">
    <button className="live-action action-primary" disabled={saving} onClick={()=>void save()}>Save resource policy</button>
   </div>
  </>}

  <p className="live-muted">Settings apply to the local Worker. GPU activity attribution depends on Windows driver support.</p>

  {message&&<p className="lifecycle-message" role="status">{message}</p>}

 </Panel>
}



const transferBytes=(value:number)=>{
 if(value>=1073741824)return `${(value/1073741824).toFixed(2)} GiB`
 if(value>=1048576)return `${(value/1048576).toFixed(2)} MiB`
 if(value>=1024)return `${(value/1024).toFixed(1)} KiB`
 return `${value} B`
}

const transferSpeed=(value?:number)=>
 value==null?'—':`${transferBytes(value)}/s`

const transferETA=(value?:number)=>{
 if(value==null||!Number.isFinite(value)||value<0)return '—'
 const seconds=Math.ceil(value)
 if(seconds>=3600)return `${Math.floor(seconds/3600)}h ${Math.floor(seconds%3600/60)}m`
 if(seconds>=60)return `${Math.floor(seconds/60)}m ${seconds%60}s`
 return `${seconds}s`
}

function TransferPanel({operations}:{operations?:Operations}){

 const transfers=operations?.transfers??[]
 const active=transfers.filter(t=>!t.finished_at)
 const recent=transfers.filter(t=>t.finished_at)

 const transferCard=(t:Transfer)=>{

  const progress=t.total_bytes>0
   ?Math.max(0,Math.min(100,t.received_bytes/t.total_bytes*100))
   :0

  return <div key={t.id} style={{
   margin:'12px 0',
   padding:'14px',
   border:'1px solid var(--border)',
   borderRadius:8
  }}>

   <div className="live-row">
    <HardDrive size={20}/>
    <div className="grow" style={{overflowWrap:'anywhere'}}>
     <strong>{t.name}</strong>
     <small>{t.kind.toUpperCase()}</small>
    </div>
    <Chip
     text={t.state}
     value={t.state==='verified'?true:t.state==='failed'?false:undefined}
    />
   </div>

   <SensorMeter
    label="Transfer progress"
    value={progress}
    detail={`${progress.toFixed(1)}%`}
   />

   <KV label="Transferred" value={`${transferBytes(t.received_bytes)} / ${transferBytes(t.total_bytes)}`}/>

   {!t.finished_at&&<>
    <KV label="Download speed" value={transferSpeed(t.bytes_per_second)}/>
    <KV label="Estimated remaining" value={transferETA(t.eta_seconds)}/>
   </>}

   <KV label="Started" value={when(t.started_at)}/>

   {t.finished_at&&<KV label="Finished" value={when(t.finished_at)}/>}

  </div>
 }

 return <div className="live-stack">

  <Panel title="Active transfers" detail="Model, runtime and Worker update artifacts">

   {!operations?<p className="live-muted">Transfer telemetry unavailable. Connect a compatible Worker.</p>:
    active.length?active.map(transferCard):
    <p className="live-muted">No active transfers.</p>}

  </Panel>

  <Panel title="Recent transfers" detail="Current Worker session">

   {recent.length?recent.map(transferCard):
    <p className="live-muted">No completed transfers reported.</p>}

  </Panel>

 </div>
}

function OperationEvents({operations}:{operations?:Operations}){

 const events=operations?.events??[]

 return <Panel title="Operation events" detail="Sanitized local Worker events">

  {!operations?<p className="live-muted">Operation telemetry unavailable.</p>:
   !events.length?<p className="live-muted">No operation events recorded.</p>:
   events.map((event,i)=><div className="live-row" key={`${event.at}-${i}`}>

    <Activity size={16}/>

    <div className="grow" style={{overflowWrap:'anywhere'}}>
     <strong>{event.message}</strong>
     <small>{when(event.at)} · {event.category}</small>
    </div>

    <Chip text={event.level} value={event.level==='error'?false:undefined}/>

   </div>)}

 </Panel>
}

function OperationLogs({operations}:{operations?:Operations}){

 const events=operations?.events??[]

 const output=[...events].reverse().map(
  e=>`[${when(e.at)}] [${e.level.toUpperCase()}] [${e.category}] ${e.message}`
 ).join('\n')

 return <Panel title="Local operation log" detail="Current Worker session · sanitized events">

  <pre style={{
   whiteSpace:'pre-wrap',
   overflowWrap:'anywhere',
   fontFamily:'monospace',
   fontSize:12,
   lineHeight:1.65,
   padding:12,
   maxHeight:560,
   overflow:'auto'
  }}>{output||(operations?'No operation events recorded.':'Worker telemetry unavailable.')}</pre>

  <p className="live-muted">This view contains structured operation events, not raw Worker stdout or stderr.</p>

 </Panel>
}


function App(){
 const unifiedDownloads=useUnifiedDownloads()

 const [state,setState]=useState<State>();const [section,setSection]=useState<Section>('Overview');const [bridgeError,setBridgeError]=useState('');const [launchMessage,setLaunchMessage]=useState('');const [launching,setLaunching]=useState(false);const [invitation,setInvitation]=useState('')
 const [actionPending,setActionPending]=useState(false)
 const [actionMessage,setActionMessage]=useState('')
 const actionLock=React.useRef(false)
 const runAction=async(method:string,args:unknown[]=[])=>{
  if(actionLock.current)return
  actionLock.current=true
  setActionPending(true)
  setActionMessage('')
  try{
   const result=await Call.ByName('main.DesktopService.'+method,...args)
   if(result!=null)setActionMessage(String(result))
   setState(await Call.ByName('main.DesktopService.GetState') as State)
  }catch{
   setActionMessage('Native Desktop request failed.')
  }finally{
   actionLock.current=false
   setActionPending(false)
  }
 }
 useEffect(()=>{let active=true;let timer:number|undefined;async function poll(){try{const result=await Call.ByName('main.DesktopService.GetState') as State;if(active){setState(result);setBridgeError('')}}catch{if(active){setState(undefined);setBridgeError('Native Desktop bridge unavailable.')}}finally{if(active)timer=window.setTimeout(poll,1000)}}void poll();return()=>{active=false;window.clearTimeout(timer)}},[])
 const snap=state?.snapshot;const compute=snap?.hardware.compute;const gpus=snap?.hardware.gpus??[];const models=compute?.models??[];const engines=compute?.engines??[];const busy=engines.some(e=>e.state.toLowerCase()==='busy');const status=snap?.availability?(stateNames[snap.availability.state]||snap.availability.state):state?.ipc_connected?(busy?'Computing':snap?.connection.inference_ready?'Ready':snap?.status.connected?'Connected':'Master offline'):state?.checked_at||bridgeError?'Worker unavailable':'Connecting';const tone=busy?'busy':snap?.connection.inference_ready?'ok':state?.ipc_connected?'warn':''
 const empty=(text:string)=><p className="live-muted">{text}</p>
 const gpuList=gpus.length?gpus.map((g,i)=><GPUCard key={`${g.uuid??g.name}-${i}`} gpu={g}/>):empty(snap?'No fresh GPU telemetry.':'Waiting for Worker IPC.')
 const network=<Panel title="Network status" detail="Live heartbeat and control channel"><KV label="Local authenticated IPC" value={yes(state?.ipc_connected)}/><KV label="Master heartbeat" value={yes(snap?.connection.http_master)}/><KV label="Control WebSocket" value={yes(snap?.connection.control_websocket)}/><KV label="Private network" value={yes(snap?.connection.private_network)}/><KV label="Local inference prerequisites" value={yes(snap?.connection.inference_ready)}/><KV label="Heartbeat latency" value={snap&&snap.status.latency_ms>=0?`${snap.status.latency_ms} ms`:'—'}/><KV label="Private address" value={snap?.connection.address||'—'}/></Panel>

 if (!state || state.enrollment_required) return (
    <main className="stable-onboarding">
        <div className="onboard-grid"/>
        <header className="onboard-header">
            <div className="onboard-brand">
                <span className="brand-mark"><span/><span/><span/></span>
                <strong>Inferion</strong>
                <span className="onboard-desktop-label">Desktop</span>
            </div>
            <span className="onboard-channel">
                <i/> PRODUCTION / STABLE
            </span>
        </header>

        <div className="onboard-layout">
            <section className="onboard-intro">
                <span className="onboard-eyebrow">
                    DISTRIBUTED INTELLIGENCE
                </span>
                <h1>Power the<br/>next generation<br/>of <em>AI.</em></h1>
                <p>
                    Connect your computing resources to a
                    distributed network built for intelligent
                    workloads.
                </p>
                <div className="onboard-features">
                    <span>01 / Secure enrollment</span>
                    <span>02 / Automatic resource setup</span>
                    <span>03 / Signed Worker updates</span>
                </div>
            </section>

            <section className="onboard-card">
                <span className="onboard-step">
                    GETTING STARTED
                </span>
                <h2>Welcome to Inferion.</h2>
                <p className="onboard-description">
                    Connect this computer to the production network.
                </p>

                {!state ? (
                    <div className="onboard-status" role="status">
                        {bridgeError || "Checking local installation…"}
                    </div>
                ) : (
                    <form onSubmit={async e => {
                        e.preventDefault();
                        if (launching) return;
                        setLaunching(true);
                        const code = invitation.trim();
                        setInvitation("");
                        try {
                            setLaunchMessage(String(
                                await Call.ByName(
                                    "main.DesktopService.EnrollWorker",
                                    code
                                )
                            ));
                        } catch {
                            setLaunchMessage("Enrollment request failed.");
                        } finally {
                            setLaunching(false);
                        }
                    }}>
                        <label htmlFor="stable-invite">
                            Worker invitation code
                        </label>
                        <div className="onboard-input-row">
                            <input
                                id="stable-invite"
                                type="password"
                                placeholder="Enter your invitation code"
                                autoComplete="off"
                                spellCheck={false}
                                required
                                minLength={64}
                                maxLength={64}
                                value={invitation}
                                onChange={e => setInvitation(e.target.value)}
                            />
                            <button
                                type="button"
                                className="onboard-paste"
                                onClick={async () => {
                                    try {
                                        setInvitation(
                                            (await navigator.clipboard.readText())
                                            .trim().slice(0, 64)
                                        );
                                    } catch {
                                        setLaunchMessage(
                                            "Use Ctrl+V to paste your invitation."
                                        );
                                    }
                                }}
                            >Paste</button>
                        </div>
                        <div className="onboard-hint">
                            Single-use invitation · 64 characters
                        </div>
                        <button
                            className="onboard-submit"
                            disabled={launching ||
                                !(/^[a-fA-F0-9]{64}$/.test(invitation.trim()))}
                            type="submit"
                        >
                            {launching ? "Connecting…" : "Join the network"}
                            <span>→</span>
                        </button>
                    </form>
                )}

                {(launchMessage || state?.launch_message) &&
                    <div className="onboard-status" role="status">
                        {launchMessage || state?.launch_message}
                    </div>
                }

                <div className="onboard-divider"/>
                <div className="onboard-help">
                    <strong>Need an invitation?</strong>
                    <p>Create one in your Inferion web dashboard.</p>
                    <a
                        href="https://clusternode.prestapp.xyz/dashboard"
                        target="_blank"
                        rel="noopener noreferrer"
                    >Open dashboard ↗</a>
                </div>
            </section>
        </div>

        <footer className="onboard-footer">
            <span>INFERION NETWORK</span>
            <span>Windows x64 · Stable channel</span>
        </footer>
    </main>
 )
 return <main className="worker-desktop-page"><section className="worker-window" aria-label="Inferion Worker desktop application"><header className="worker-titlebar"><div className="worker-app-logo"><img className="inferion-brand-symbol" src={new URL('./inferion-symbol.svg',import.meta.url).href} alt=""/><span className="live-brand inferion-brand-lockup"><img className="inferion-brand-wordmark" src={new URL('./inferion-wordmark.svg',import.meta.url).href} alt="Inferion"/><b>Worker</b></span><i className="titlebar-divider"/><span><i className={`live-dot-state ${tone}`}/>{status}</span></div><button className="live-action" onClick={()=>{void Call.ByName('main.DesktopService.HideWindow').catch(()=>setBridgeError('Unable to hide native window.'))}}>Hide to tray</button><UnifiedDownloadIndicator
    data={unifiedDownloads}
    openDownloads={()=>setSection('Downloads')}
    openUpdates={()=>setSection('Updates')}/></header><div className="worker-app-layout"><aside className="worker-side-nav"><div className="worker-node-card"><div className="worker-node-avatar"><Cpu size={16}/></div><div><strong>Local Worker</strong><small>{state?.channel?.toUpperCase()||'—'} CHANNEL</small></div></div><div className="worker-nav-label">WORKER</div>{nav.map(({label,icon:Icon})=><button key={label} onClick={()=>setSection(label)} className={`worker-nav-item ${section===label?'active':''}`}><Icon size={15}/><span>{label}</span></button>)}<div className="worker-side-bottom"><div className="worker-connected-card"><span className={`live-dot-state ${tone}`}/><span><strong>{status}</strong><small>{state?.ipc_connected?'Authenticated local IPC':'Waiting for Worker'}</small></span></div><div className="worker-version live-version"><span>WORKER VERSION</span><b>{snap?.version.version||'—'} <ShieldCheck size={11}/></b></div></div></aside><div className="worker-app-main"><div className="worker-content-header"><div><div className="worker-breadcrumb">WORKER / <b>{section.toUpperCase()}</b></div><h1>{section}</h1></div><span className={`live-chip ${tone==='ok'?'ok':tone==='warn'?'warn':''}`}>{status}</span></div><div className="worker-content-scroll">{(bridgeError||state?.error)&&<div className="live-error">{bridgeError||state?.error}<br/>Reconnecting to local Worker IPC. Use Worker controls to manage execution.{state&&!state.ipc_connected&&!bridgeError&&<div style={{marginTop:10}}>{state.enrollment_required?<form onSubmit={async e=>{e.preventDefault();if(launching)return;setLaunching(true);const code=invitation.trim();setInvitation('');try{setLaunchMessage(String(await Call.ByName('main.DesktopService.EnrollWorker',code)))}catch{setLaunchMessage('Enrollment request failed.')}finally{setLaunching(false)}}}><h3>Join Inferion</h3><p>Create a Worker invitation at clusternode.prestapp.xyz/dashboard. Paste the 64-character code here. This will register your machine and begin preparing its compute resources.</p><input aria-label="Worker invitation" type="password" autoComplete="off" spellCheck={false} required minLength={64} maxLength={64} value={invitation} onChange={e=>setInvitation(e.target.value)} style={{width:'100%',maxWidth:440,padding:10,margin:'8px 0',fontSize:14,border:'1px solid #a8afc0',borderRadius:6}}/><button className="live-action" disabled={launching||!(/^[a-fA-F0-9]{64}$/.test(invitation.trim()))} type="submit">{launching?'Starting…':'Join network'}</button></form>:<button className="live-action" disabled={launching} onClick={async()=>{setLaunching(true);try{setLaunchMessage(String(await Call.ByName('main.DesktopService.StartWorker')))}catch{setLaunchMessage('Native Worker launch request failed.')}finally{setLaunching(false)}}}>{launching?'Starting…':'Start bundled Worker'}</button>}{(launchMessage||state?.launch_message)&&<p role="status" style={{marginTop:8}}>{launchMessage||state?.launch_message}</p>}</div>}</div>}
 {(section==='Overview'||section==='Inference jobs')&&state&&<WorkerControls state={state} onAction={runAction} pending={actionPending} message={actionMessage||state.launch_message||''}/>}
 {section==='Overview'&&<><div className="worker-metrics"><Metric label="GPU DEVICES" value={snap?String(gpus.length):'—'} detail="Fresh hardware cache" icon={Cpu}/><Metric label="VERIFIED MODELS" value={compute?String(models.filter(m=>m.installed&&m.verified).length):'—'} detail="Local model health" icon={Box}/><Metric label="BUSY ENGINES" value={compute?String(engines.filter(e=>e.state.toLowerCase()==='busy').length):'—'} detail="Not a scheduler queue" icon={Zap}/><Metric label="HEARTBEAT" value={snap&&snap.status.latency_ms>=0?`${snap.status.latency_ms} ms`:'—'} detail="Master response" icon={Gauge}/></div><div className="live-grid"><div><div className="live-section-title">GPU devices</div>{gpuList}</div><div className="live-stack"><SystemTelemetry system={snap?.hardware.system}/>{network}<Panel title="Storage"><KV label="Free" value={gib(compute?.disk_free_mb)}/><KV label="Total" value={gib(compute?.disk_total_mb)}/></Panel></div></div></>}

    {section!=='Updates'&&(
      newerRelease(
        state?.updates?.worker,
        state?.ipc_connected?snap?.version.release_sequence:undefined
      )||
      newerRelease(
        state?.updates?.desktop,
        state?.updates?.desktop_sequence
      )
    )&&<div className="worker-panel live-panel"
      style={{marginBottom:16}}>
      <div className="live-row">
        <UpdateIcon size={20}/>
        <div className="grow">
          <strong>Update available</strong>
          <small>A newer signed Stable release is available.</small>
        </div>
        <button className="live-action"
          onClick={()=>setSection('Updates')}>
          View updates
        </button>
      </div>
    </div>}
    {section==='Updates'&&<UpdatesView
      updates={state?.updates}
      worker={state?.ipc_connected?snap?.version:undefined}
    />}
    {section==='GPU devices'&&gpuList}
    {section==='Telemetry'&&<TelemetryView
      hardware={state?.ipc_connected
        ? snap?.hardware as TelemetryHardware | undefined
        : undefined}
      available={snap?.status.available}
      latency={snap?.status.latency_ms}
    />}

 {section==='Downloads'
    ? <UnifiedDownloadsView
        data={unifiedDownloads}
        openUpdates={()=>setSection('Updates')}/>
    : null}
 {section==='Models & runtimes'&&<div className="live-stack"><Panel title="Model library" detail="Installed and verified models reported by Worker">{models.length?models.map(m=><div className="live-row" key={m.id}><Box size={17}/><div className="grow"><strong>{m.id}</strong><small>{m.revision} · {gib(m.total_bytes/1048576)}</small></div><Chip value={m.installed&&m.verified} text={m.installed&&m.verified?'Verified':m.installed?'Unverified':'Not installed'}/></div>):empty(compute?'No model records.':'Waiting for telemetry.')}</Panel><Panel title="Runtime health"><KV label="Runtime ready" value={yes(compute?.runtime_ready)}/><KV label="CUDA initialized" value={yes(compute?.cuda_initialized)}/><KV label="Vulkan initialized" value={yes(compute?.vulkan_initialized)}/><KV label="Runtime recovery pending" value={yes(compute?.runtime_recovery_pending)}/><KV label="Model recovery pending" value={yes(compute?.model_recovery_pending)}/></Panel><TransferPanel operations={snap?.operations}/></div>}
 {section==='Inference jobs'&&<Panel title="Inference engines" detail="Live engine states, not job history">{engines.length?engines.map((e,i)=><div className="live-row" key={`${e.gpu_uuid}-${e.runtime_id}-${i}`}><Zap size={17}/><div className="grow"><strong>{e.model_id}</strong><small>{e.backend} · {e.runtime_id} · {e.context_tokens.toLocaleString()} context</small><small>{e.completed_requests} completed · {e.reused_requests} reused</small></div><Chip text={e.state}/></div>):empty(compute?'No active engine records.':'Waiting for telemetry.')}<p>Individual job history is not yet available. Use Worker controls to cancel active executions.</p></Panel>}
 {section==='Activity'&&<OperationEvents operations={snap?.operations}/>}
 {section==='Activity'&&<Panel title="Current activity" detail="Last observed timestamps, not an event log"><KV label="Last local IPC check" value={when(state?.checked_at)}/><KV label="Last heartbeat attempt" value={when(snap?.status.heartbeat_at)}/><KV label="Private network update" value={when(snap?.connection.updated_at)}/><KV label="Compute measurement" value={when(compute?.measured_at)}/></Panel>}
 {section==='Logs'&&<OperationLogs operations={snap?.operations}/>}
 {section==='Settings'&&<div className="live-stack"><Panel title="Worker identity"><KV label="Master origin" value={state?.master||'—'}/><KV label="Release channel" value={state?.channel||'—'}/><KV label="Worker version" value={snap?.version.version||'—'}/><KV label="Release sequence" value={snap?.version.release_sequence||'—'}/><KV label="IPC protocol" value={snap?String(snap.protocol.ipc_version):'—'}/></Panel>{state&&<DesktopSettings state={state} pending={actionPending} onAction={runAction}/>}<ResourcePolicySettings/>
    {actionMessage&&<p className="lifecycle-message" role="status">{actionMessage}</p>}</div>}
 </div><div className="worker-bottom-status"><span><span className={`live-dot-state ${tone}`}/>{status}</span><span>Last check: {when(state?.checked_at)}</span></div></div></div><div className="worker-window-foot"><span>INFERION WORKER <b>{snap?.version.version||'—'}</b></span><span>Independent nodes. Collective intelligence.</span><span>Authenticated local management</span></div></section></main>
}
createRoot(document.getElementById('root')!).render(<App/>)
