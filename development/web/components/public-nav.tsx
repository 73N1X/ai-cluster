import Link from 'next/link'
import { ArrowUpRight } from 'lucide-react'
export default function PublicNav() {
  return <nav className="public-nav"><Link href="/" className="public-brand"><span className="brand-mark"><span/><span/><span/></span>inferion</Link><div className="public-links"><Link href="/">Platform</Link><Link href="/download">Downloads</Link><Link href="/docs">Documentation</Link></div><Link className="public-login" href="/login">Sign in <ArrowUpRight size={16}/></Link></nav>
}
