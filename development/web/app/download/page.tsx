import Link from 'next/link'
import { Download, MonitorDown, ShieldCheck } from 'lucide-react'
import PublicNav from '@/components/public-nav'
import { stableReleaseAvailable } from '@/lib/stable-release'
import { readStableInstaller } from '@/lib/stable-installer-manifest'
export const dynamic = 'force-dynamic'
export default async function DownloadPage(){
    const stableRelease = await readStableInstaller();
    const available = await stableReleaseAvailable();
    return <main className="downloads-page"><PublicNav/><section className="downloads-hero"><div className="downloads-hero-main"><div className="dl-eyebrow">INFERION · PRODUCTION BETA</div><h1>Join the network.</h1><p>One Windows installer for Inferion Desktop and Worker. Register with your account invitation, then create a Worker invitation in your dashboard.</p><Link className="dl-secondary" href="/register">Create account</Link></div><div className="downloads-hero-art"><img src="/inferion-network.png" alt="Distributed network"/></div></section><section className="download-section"><div className="release-cards"><article className="release-card web-release"><div className="release-title"><MonitorDown size={28}/><div><h3>Windows x64</h3><p>{stableRelease
      ? `Stable Worker ${stableRelease.workerVersion} · Desktop ${stableRelease.desktopVersion}`
      : 'Stable release unavailable'}</p></div></div>{stableRelease && <dl className="release-facts"><div><dt>File</dt><dd>{stableRelease.filename}</dd></div><div><dt>Size</dt><dd>{(stableRelease.size/1048576).toFixed(2)} MiB</dd></div><div><dt>SHA-256</dt><dd><code>{stableRelease.sha256}</code></dd></div></dl>}{available && stableRelease?<a className="dl-primary" href={stableRelease.downloadURL} download="InferionSetup.exe"><Download size={18}/> Download Inferion</a>:<p className="beta-callout">Stable installer unavailable. Please try again later.</p>}<p><ShieldCheck size={18}/> {stableRelease
      ? 'Release manifest verified with Ed25519. Installer is not Authenticode-signed.'
      : 'Release verification unavailable.'}</p></article></div></section><section className="download-how"><h2>Getting started</h2><ol className="web-steps"><li>Register with an account invitation and sign in.</li><li>In your dashboard create a Worker invitation.</li><li>Install Inferion on Windows x64 with WebView2 and compatible GPU drivers. Stop any running DEV Worker before starting stable.</li><li>Enter your Worker invitation in Desktop. Keep the application running while it prepares resources.</li></ol><p>Linux and Desktop self-updates are pending.</p></section></main>}
