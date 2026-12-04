import Link from 'next/link'
import { ArrowLeft, ShieldCheck } from 'lucide-react'
import { redirect } from 'next/navigation'
import { readWebSession } from '@/lib/web-session'
import AccountForm from '@/components/account-form'
export const dynamic = 'force-dynamic'
export default async function LoginPage({searchParams}:{searchParams:Promise<{registered?:string}>}) {
 const s=await readWebSession();if(s)redirect(s.role==='admin'?'/admin':'/dashboard');const registered=(await searchParams).registered==='1'
 return <main className="login-page"><div className="login-art"><Link href="/" className="public-brand"><span className="brand-mark"><span/><span/><span/></span>inferion</Link><div className="login-art-copy"><div className="public-eyebrow"><span/> DISTRIBUTED AI COMPUTE</div><h1>Independent nodes.<br/><em>Collective intelligence.</em></h1><p>One network for independently operated GPU resources.</p><div className="login-orbit"><span/><span/><span/><b/></div></div></div><div className="login-form-side"><Link href="/" className="back-home"><ArrowLeft size={18}/> Back to Inferion</Link><div className="login-form-wrap"><div className="login-form-icon"><ShieldCheck size={24}/></div><div className="public-eyebrow">PRODUCTION BETA</div><h2>Welcome to Inferion</h2><p>Sign in to manage your account and computing resources.</p>{registered&&<div className="beta-callout">Account created. Sign in with your username and password.</div>}<AccountForm/></div></div></main>
}
