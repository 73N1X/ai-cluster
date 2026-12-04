import Link from 'next/link'
import { ArrowLeft, ShieldCheck } from 'lucide-react'
import AccountForm from '@/components/account-form'
import { readWebSession } from '@/lib/web-session'
import { redirect } from 'next/navigation'
export const dynamic='force-dynamic'
export default async function RegisterPage(){const s=await readWebSession();if(s)redirect(s.role==='admin'?'/admin':'/dashboard');return <main className="login-page"><div className="login-art"><Link href="/" className="public-brand"><span className="brand-mark"><span/><span/><span/></span>inferion</Link><div className="login-art-copy"><div className="public-eyebrow">INFERION PRIVATE BETA</div><h1>Join the network.<br/><em>Build together.</em></h1><p>Contribute independent GPU resources to the Inferion network.</p></div></div><div className="login-form-side"><Link href="/" className="back-home"><ArrowLeft size={18}/> Back to Inferion</Link><div className="login-form-wrap"><div className="login-form-icon"><ShieldCheck size={24}/></div><div className="public-eyebrow">ACCOUNT REGISTRATION</div><h2>Create your account</h2><p>Use an account invitation provided by an administrator. Worker invitations are separate.</p><AccountForm register/></div></div></main>}
