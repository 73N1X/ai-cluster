"use client"

import {useEffect,useState} from "react"

type APIKey={
    id:string
    name:string
    hint:string
    status:string
    created_at:number
    expires_at:number
    last_used_at:number
    requests:number
    legacy:boolean
}

const endpoint="/api/web/admin/api-keys"

const date=(v:number)=>
    v?new Date(v*1000).toLocaleString():"—"

export function APIKeysPanel(){

    const [keys,setKeys]=useState<APIKey[]>([])
    const [name,setName]=useState("Kilo Code")
    const [expiry,setExpiry]=useState(0)
    const [secret,setSecret]=useState("")
    const [error,setError]=useState("")
    const [busy,setBusy]=useState(false)
    const [enabled,setEnabled]=useState(false)

    async function refresh(){

        const res=await fetch(endpoint,{
            credentials:"same-origin",
            cache:"no-store"
        })

        if(!res.ok){
            throw new Error("Unable to load API keys")
        }

        const data=await res.json()

        setKeys(data.keys)
        setEnabled(data.api_enabled)
    }

    useEffect(()=>{
        refresh().catch(e=>setError(String(e.message)))
    },[])

    async function change(action:Record<string,unknown>){

        setBusy(true)
        setError("")
        setSecret("")

        try{

            const session=await fetch("/api/web/session",{
                credentials:"same-origin",
                cache:"no-store"
            })

            if(!session.ok){
                throw new Error("Session expired")
            }

            const data=await session.json()
            const csrf=data.csrf??data.CSRF??data.csrf_token

            if(typeof csrf!=="string"||!csrf){
                throw new Error("CSRF token unavailable")
            }

            const response=await fetch(endpoint,{
                method:"POST",
                credentials:"same-origin",
                cache:"no-store",
                headers:{
                    "Content-Type":"application/json",
                    "X-Inferion-CSRF":csrf
                },
                body:JSON.stringify(action)
            })

            const result=await response.json()

            if(!response.ok){
                throw new Error(
                    typeof result.error==="string"?
                    result.error:"API key operation failed"
                )
            }

            if(result.api_key){
                setSecret(result.api_key)
            }

            await refresh()

        }catch(e){

            setError(e instanceof Error?e.message:String(e))

        }finally{

            setBusy(false)
        }
    }

    return <section className="panel live-panel" id="api-keys">

        <div style={{
            display:"flex",
            justifyContent:"space-between",
            alignItems:"center",
            gap:12,
            flexWrap:"wrap"
        }}>
            <div>
                <h3>API Keys</h3>
                <p>Manage credentials for Kilo Code and other AI clients.</p>
            </div>

            <button disabled={busy}
                onClick={()=>refresh().catch(e=>setError(e.message))}>
                Refresh
            </button>
        </div>

        <div className="metric-grid">
            {[
                ["Active keys",keys.filter(k=>k.status==="active").length],
                ["Authorized requests",keys.reduce((n,k)=>n+k.requests,0)],
                ["Inference API",enabled?"Enabled":"Disabled"]
            ].map(([label,value])=>
                <article className="metric-card" key={label}>
                    <div className="metric-top">{label}</div>
                    <div className="metric-value">{value}</div>
                </article>
            )}
        </div>

        <div style={{margin:"20px 0"}}>
            <small>OpenAI-compatible Base URL</small>
            <p>
                <code>{typeof window==="undefined"?
                    "/v1":window.location.origin+"/v1"}</code>
            </p>
            <button onClick={()=>
                navigator.clipboard.writeText(window.location.origin+"/v1")
                    .catch(()=>setError("Clipboard unavailable"))
            }>Copy Base URL</button>
        </div>

        <form className="live-form" onSubmit={e=>{
            e.preventDefault()
            void change({
                action:"create",
                name,
                expiry_days:expiry
            })
        }}>
            <label>
                Application name
                <input required maxLength={100}
                    value={name}
                    onChange={e=>setName(e.target.value)}/>
            </label>

            <label>
                Expiration
                <select value={expiry}
                    onChange={e=>setExpiry(Number(e.target.value))}>
                    <option value={0}>Never</option>
                    <option value={30}>30 days</option>
                    <option value={90}>90 days</option>
                    <option value={365}>1 year</option>
                </select>
            </label>

            <button type="submit" disabled={busy||!name.trim()}>
                Create API Key
            </button>
        </form>

        {secret&&<div className="panel" style={{margin:"16px 0",padding:16}}>
            <h4>Save your new API Key</h4>
            <p>This is the only time the complete key will be shown.</p>
            <input readOnly value={secret}
                aria-label="New API key" style={{width:"100%"}}/>
            <button onClick={()=>
                navigator.clipboard.writeText(secret)
                    .catch(()=>setError("Clipboard unavailable"))
            }>Copy API Key</button>
            <button onClick={()=>setSecret("")}>Dismiss</button>
        </div>}

        {error&&<p role="alert" style={{color:"#ef4444"}}>{error}</p>}

        <div style={{overflowX:"auto",marginTop:20}}>
            <table style={{width:"100%",textAlign:"left",borderSpacing:"0 12px"}}>
                <thead>
                    <tr>
                        {["Name","Key","Status","Expires","Last used","Requests","Actions"]
                            .map(h=><th key={h}>{h}</th>)}
                    </tr>
                </thead>
                <tbody>
                    {keys.map(k=><tr key={k.id}>
                        <td>{k.name}</td>
                        <td><code>{k.hint}</code></td>
                        <td>{k.status}</td>
                        <td>{k.expires_at?date(k.expires_at):"Never"}</td>
                        <td>{date(k.last_used_at)}</td>
                        <td>{k.requests.toLocaleString()}</td>
                        <td>
                            {k.status!=="revoked"&&<>
                                {["active","disabled"].includes(k.status)&&<>
                                    <button disabled={busy} onClick={()=>
                                        change({
                                            action:k.status==="active"?
                                                "disable":"enable",
                                            id:k.id
                                        })
                                    }>
                                        {k.status==="active"?"Disable":"Enable"}
                                    </button>

                                    <button disabled={busy} onClick={()=>{
                                        if(window.confirm(
                                            "Rotate this key? The old key will stop working immediately."
                                        )){
                                            void change({action:"rotate",id:k.id})
                                        }
                                    }}>Rotate</button>
                                </>}

                                <button disabled={busy} onClick={()=>{
                                    if(window.confirm(
                                        "Permanently revoke this API key?"
                                    )){
                                        void change({action:"revoke",id:k.id})
                                    }
                                }}>Revoke</button>
                            </>}
                        </td>
                    </tr>)}
                </tbody>
            </table>
        </div>

        {!keys.length&&<p>No managed API keys yet.</p>}

    </section>
}
