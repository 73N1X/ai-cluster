'use client'
import Link from 'next/link'
import { useState, type FormEvent } from 'react'
import { ArrowRight } from 'lucide-react'
export default function AccountForm({register=false}:{register?:boolean}) {
 const [busy,setBusy]=useState(false),[error,setError]=useState('')
 async function submit(e:FormEvent<HTMLFormElement>){
  e.preventDefault(); if(busy)return;setBusy(true);setError('');const form=e.currentTarget;const f=new FormData(form)
  const body={username:String(f.get('username')??''),password:String(f.get('password')??''),...(register?{invitation:String(f.get('invitation')??'').trim()}:{})}
  try {
   if(register&&body.password!==String(f.get('confirm')??'')){setError('Passwords do not match.');return}
   const r=await fetch(register?'/api/web/register':'/api/web/login',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json'},body:JSON.stringify(body),cache:'no-store',redirect:'error'})
   if(!r.ok){const v=await r.json().catch(()=>({}));setError(typeof v.error==='string'?v.error:`Request failed (${r.status}).`);return}
   form.reset();if(register){window.location.assign('/login?registered=1');return}
   const v=await r.json();if(v.role!=='admin'&&v.role!=='user')throw new Error('Invalid role');window.location.assign(v.role==='admin'?'/admin':'/dashboard')
  }catch{setError('Unable to contact the authentication service. Try again.')}finally{setBusy(false)}
 }
 return <><form className="web-account-form" method="post" action={register?'/api/web/register':'/api/web/login'} onSubmit={submit}><label>Username<input name="username" autoComplete="username" required maxLength={register?32:128} minLength={register?3:1} placeholder="Your username"/></label>{register&&<label>Account invitation<input name="invitation" autoComplete="off" spellCheck={false} required minLength={64} maxLength={64} placeholder="64-character invitation"/></label>}<label>Password<input name="password" type="password" autoComplete={register?'new-password':'current-password'} required minLength={register?12:1} maxLength={72}/></label>{register&&<label>Confirm password<input name="confirm" type="password" autoComplete="new-password" required minLength={12} maxLength={72}/></label>}{error&&<p className="web-auth-error" role="alert">{error}</p>}<button className="public-cta" disabled={busy} type="submit">{busy?'Please wait…':register?'Create account':'Sign in'} <ArrowRight size={18}/></button></form><p className="web-account-alt">{register?'Already have an account?':'Have an account invitation?'} <Link href={register?'/login':'/register'}>{register?'Sign in':'Create an account'}</Link></p></>
}
