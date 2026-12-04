'use client'
import {APIKeysPanel} from './api-keys-panel'

import {
    WorkerStatus,
    type WorkerPresentation,
} from "./worker-status";

function legacyWorkerPresentation(
    state: string,
): WorkerPresentation {

    if (state === "Offline") {

        return {
            status: "Offline",
            reason: "No recent heartbeat",
            connected: false,
            accepting: false,
        };
    }

    if (state === "Online") {

        return {
            status: "Online",
            reason: "Available for inference",
            connected: true,
            accepting: true,
        };
    }

    return {
        status: "Unavailable",
        reason: "Restriction reason not reported",
        connected: true,
        accepting: false,
    };
}

import { useEffect,useState } from 'react'
import Link from 'next/link'
import { Activity,Box,Cpu,Download,FileCode2,Gauge,Globe2,HardDrive,KeyRound,LayoutDashboard,LifeBuoy,ListFilter,Menu,Network,Plus,Settings2,ShieldCheck,Sparkles,SquareTerminal,Zap,ExternalLink,LogOut,RefreshCw } from 'lucide-react'
import ManagementConsole from './management-console'
import { LiveSection, type LiveNode, type LiveData } from './live-infrastructure'
import type { WebSession } from '@/lib/web-session'
type GPU={name:string;vendor:string;backend:string;total_mb:number;free_mb:number}
type Node=LiveNode
type Data={live?:LiveData;nodes:Node[];version?:string;observed_at?:string;node_limit?:number;contributors?:{username:string;created_at:number}[];invitations?:{id:string;kind:string;state:string;expires_at:number}[];audit?:{at:number;action:string;target:string}[]}
const groups=[{title:'INFRASTRUCTURE',items:[{name:'Overview',icon:LayoutDashboard},{name:'Workers',icon:Cpu},{name:'GPU Resources',icon:HardDrive},{name:'Network Topology',icon:Network}]},{title:'AI COMPUTE',items:[{name:'Models',icon:Box},{name:'Runtimes',icon:SquareTerminal},{name:'Inference',icon:Zap},{name:'Job Queue',icon:ListFilter},{name:'Performance',icon:Activity},{name:'Playground',icon:Sparkles}]},{title:'MANAGEMENT',items:[{name:'Contributors',icon:Globe2},{name:'Invitations',icon:Plus},{name:'Releases',icon:Download},{name:'API Keys',icon:KeyRound},{name:'Usage & Analytics',icon:Gauge},{name:'Audit Logs',icon:ShieldCheck},{name:'Command Center',icon:Activity},{name:'Alerts Center',icon:LifeBuoy},{name:'Settings',icon:Settings2}]},{title:'DEVELOPER',items:[{name:'API Documentation',icon:FileCode2},{name:'Integrations',icon:ExternalLink},{name:'System Health',icon:LifeBuoy}]}]
const userGroups=[{title:'MY ACCOUNT',items:[{name:'Overview',icon:LayoutDashboard},{name:'Workers',icon:Cpu},{name:'GPU Resources',icon:HardDrive},{name:'Invitations',icon:Plus},{name:'Settings',icon:Settings2},{name:'Releases',icon:Download},{name:'API Documentation',icon:FileCode2}]}]
const gb=(mb:number)=>(mb/1024).toFixed(2)+' GiB'
const date=(value:number|string)=>new Date(typeof value==='number'?value*1000:value).toLocaleString()
function Table({headers,rows}:{headers:string[];rows:import("react").ReactNode[][]}){return <div className="table-wrap"><table className="data-table"><thead><tr>{headers.map(h=><th key={h}>{h}</th>)}</tr></thead><tbody>{rows.length?rows.map((r,i)=><tr key={i}>{r.map((v,j)=><td key={j}>{v}</td>)}</tr>):<tr><td colSpan={headers.length}>No records available.</td></tr>}</tbody></table></div>}
export default function LiveConsole({session}:{session:WebSession}){
 const admin=session.role==='admin';const [section,setSection]=useState('Overview'),[data,setData]=useState<Data|null>(null),[error,setError]=useState(''),[actionError,setActionError]=useState(''),[invite,setInvite]=useState<{invitation:string;expires_at:string}|null>(null),[busy,setBusy]=useState(false),[mobile,setMobile]=useState(false),[refresh,setRefresh]=useState(0)
 useEffect(()=>{let active=true;const controller=new AbortController();let timer:ReturnType<typeof setTimeout>;async function load(){try{const r=await fetch(admin?'/api/web/admin/overview':'/api/web/me/nodes',{cache:'no-store',credentials:'same-origin',signal:controller.signal});if(r.status===401){window.location.assign('/login');return}if(!r.ok)throw new Error('Unable to load network data');const d=await r.json() as Data;if(active){setData(d);setError('')}}catch{if(active){setData(null);setError('The control plane is temporarily unavailable.')}}finally{if(active)timer=setTimeout(load,3000)}}load();return()=>{active=false;controller.abort();clearTimeout(timer)}},[admin,refresh])
 async function action(path:string){if(busy)return;setBusy(true);setActionError('');setInvite(null);try{const r=await fetch(path,{method:'POST',headers:{'X-Inferion-CSRF':session.csrf},credentials:'same-origin',cache:'no-store',redirect:'error'});if(r.status===401){window.location.assign('/login');return}const v=await r.json();if(!r.ok){setActionError(v.error||'Request failed.');return}if(path.endsWith('/logout')){window.location.assign('/login');return}setInvite(v);setRefresh(n=>n+1)}catch{setActionError('Unable to contact the control plane.')}finally{setBusy(false)}}
 const nodes=data?.nodes??[];const online=nodes.filter(n=>n.state==='Online');const gpus=online.flatMap(n=>n.gpus);const total=gpus.reduce((a,g)=>a+g.total_mb,0);const free=gpus.reduce((a,g)=>a+g.free_mb,0)
 const activeGroups=admin?groups:userGroups;const nodeTable=<Table headers={['Hostname','Status','OS','Version','GPUs',...(admin?['Owner']:[]),'Last seen']} rows={nodes.map(n=>[n.hostname,<WorkerStatus key={n.id} presentation={n.presentation??legacyWorkerPresentation(n.state)}/>,n.os,n.version,n.gpus.length,...(admin?[n.owner||'Unassigned']:[]),date(n.last_seen)])}/>
 return <div className="app-shell live-console"><aside className={`sidebar ${mobile?'sidebar-open':''}`}><div className="brand"><Link className="brand-link" href="/"><span className="brand-mark"><span/><span/><span/></span>inferion</Link></div><div className="workspace-switch"><div className="workspace-avatar">I</div><span><strong>Inferion</strong><small>{admin?'Administrator':'Contributor'}</small></span></div><div className="env-label">ENVIRONMENT</div><div className="environment"><span className="env-dot production"/>Production</div><nav className="sidebar-nav">{activeGroups.map(group=><div className="nav-group" key={group.title}><div className="nav-heading">{group.title}</div>{group.items.map(({name,icon:Icon})=><button className={`nav-item ${section===name?'active':''}`} key={name} onClick={()=>{setSection(name);setMobile(false);setInvite(null);setActionError('')}}><Icon size={18}/><span>{name}</span></button>)}</div>)}</nav><div className="sidebar-bottom"><div className="profile"><div className="profile-avatar">{session.username.slice(0,2).toUpperCase()}</div><span><strong>{session.username}</strong><small>{admin?'Administrator':'Contributor'}</small></span></div></div></aside>{mobile&&<button className="mobile-scrim" onClick={()=>setMobile(false)} aria-label="Close menu"/>}<main className="main-column"><header className="topbar"><button className="mobile-menu" onClick={()=>setMobile(true)} aria-label="Open menu"><Menu size={20}/></button><div className="breadcrumbs"><span>Inferion</span><strong>{section}</strong></div><div className="top-actions"><button className="outline-button" onClick={()=>setRefresh(n=>n+1)}><RefreshCw size={15}/> Refresh</button><button className="outline-button" disabled={busy} onClick={()=>action('/api/web/logout')}><LogOut size={15}/> Sign out</button></div></header><div className="page-content"><div className="page-heading"><div><div className="eyebrow">PRODUCTION · {admin?'ADMINISTRATION':'MY ACCOUNT'}</div><h1>{section}</h1><p>{admin?'Control plane and infrastructure management.':'Manage your account and registered Workers.'}</p></div></div>{error&&<p className="web-auth-error" role="alert">{error}</p>}{actionError&&<p className="web-auth-error" role="alert">{actionError}</p>}{!data&&!error&&<p>Loading control plane data…</p>}
 {data&&section==='Overview'&&<>{admin&&<APIKeysPanel/>}<div className="metric-grid">{[['Registered Workers',nodes.length],['Available Workers',online.length],['Available GPUs',gpus.length],['Free / total VRAM',`${gb(free)} / ${gb(total)}`]].map(([label,value])=><article className="metric-card" key={label}><div className="metric-top">{label}</div><div className="metric-value">{value}</div><div className="metric-period">Current reported snapshot</div></article>)}</div><section className="panel live-panel"><div className="panel-heading"><h3>{admin?'Registered Workers':'My Workers'}</h3></div>{nodeTable}</section></>}
 {data&&section==='Workers'&&<section className="panel live-panel">{!admin&&<p>Account limit: {data.node_limit} Workers. Existing unassigned nodes are not automatically claimed.</p>}{nodeTable}</section>}
 {data&&section==='GPU Resources'&&<section className="panel live-panel"><Table headers={['Worker','GPU','Vendor','Backend','Total VRAM','Free VRAM','Worker status']} rows={nodes.flatMap(n=>n.gpus.map(g=>[n.hostname,g.name,g.vendor,g.backend,gb(g.total_mb),gb(g.free_mb),n.state]))}/></section>}
 {data&&section==='Contributors'&&admin&&<section className="panel live-panel"><Table headers={['Username','Created']} rows={(data.contributors??[]).map(c=>[c.username,date(c.created_at)])}/></section>}
 {section==='Invitations'&&<section className="panel live-panel"><h3>{admin?'Create invitations':'Register a Worker'}</h3><p>{admin?'Account invitations and Worker invitations are single-use and separate.':'Create a one-time code for a new Worker. It expires after 15 minutes. Paste this code in the stable Desktop enrollment form.'}</p><div className="live-actions">{admin&&<button className="primary-button" disabled={busy} onClick={()=>action('/api/web/admin/account-invitations')}><Plus size={16}/> Account invitation</button>}<button className="primary-button" disabled={busy} onClick={()=>action(admin?'/api/web/admin/worker-invitations':'/api/web/me/worker-invitations')}><Plus size={16}/> Worker invitation</button></div>{invite&&<div className="beta-callout live-secret"><strong>Copy this one-time invitation now.</strong><input readOnly value={invite.invitation} aria-label="Invitation code" onFocus={e=>e.currentTarget.select()}/><p>Expires: {date(invite.expires_at)}</p><button className="outline-button" onClick={async()=>{try{await navigator.clipboard.writeText(invite.invitation)}catch{setActionError('Select and copy the code manually.')}}}>Copy code</button></div>}{admin&&data&&<Table headers={['Reference','Kind','Status','Expires']} rows={(data.invitations??[]).map(i=>[i.id,i.kind,i.state,date(i.expires_at)])}/>}</section>}
 {data&&section==='Audit Logs'&&admin&&<section className="panel live-panel"><Table headers={['Time','Action','Target']} rows={(data.audit??[]).map(a=>[date(a.at),a.action,a.target])}/></section>}
 {data&&section==='System Health'&&admin&&!data.live&&<section className="panel live-panel"><h3>Master API</h3><p>Responding · Version {data.version} · {data.observed_at?date(data.observed_at):'Unknown'}</p><p>This is API availability, not a guarantee that all inference resources are ready.</p></section>}
 {section==='Settings'&&<section className="panel live-panel"><h3>Account</h3><p>Username: {session.username}</p><p>Role: {session.role}</p><p>Password changes and recovery are not yet enabled.</p></section>}
 {section==='Releases'&&!admin&&<section className="panel live-panel"><Link className="public-cta" href="/download">View releases</Link></section>}{section==='API Documentation'&&<section className="panel live-panel"><Link className="public-cta" href="/docs">Read documentation</Link></section>}
 {admin&&data&&['Workers','Command Center','Alerts Center'].includes(section)&&<ManagementConsole section={section} nodes={nodes} csrf={session.csrf}/>}
 {admin&&data&&<LiveSection section={section} nodes={nodes} live={data.live} version={data.version} observedAt={data.observed_at}/>}
 <footer className="page-footer"><span>INFERION · PRODUCTION</span><span>{data?.version??''}</span></footer></div></main></div>
}
