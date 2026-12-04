export type InstallerPlatform = 'Windows' | 'Linux'
export type InstallerFormat = 'Installer' | 'DEB package' | 'AppImage' | 'Headless CLI'
export type WorkerRelease = { version: string; channel: string; released: string; size: string; format: InstallerFormat; platform: InstallerPlatform; checksum: string; signature: string; filename: string }
export type WorkerGpu = { id: string; name: string; vendor: 'NVIDIA' | 'AMD'; memory: number; allocated: number; utilization: number; temperature: number; runtime: string }
export type WorkerModel = { name: string; quant: string; size: string; state: 'Ready' | 'Downloading' | 'Available'; progress: number; speed: string; remaining: string }
export type WorkerJob = { id: string; model: string; status: 'Streaming' | 'Queued' | 'Completed'; tokens: number; speed: string; elapsed: string }
export type WorkerActivity = { id: string; title: string; detail: string; time: string; tone: 'success' | 'info' | 'warning' }

export const workerReleases: WorkerRelease[] = [
  { version: '0.8.3-dev', channel: 'Development', released: 'Nov 21, 2026', size: '84.2 MB', format: 'Installer', platform: 'Windows', checksum: '8c29d49a42ee7026b69017a923f12d75b4e6c1694aa71d5b7ce43ff73d2e91b8', signature: 'Ed25519 · verified', filename: 'inferion-worker_0.8.3-dev_windows_x64.exe' },
  { version: '0.8.3-dev', channel: 'Development', released: 'Nov 21, 2026', size: '78.6 MB', format: 'DEB package', platform: 'Linux', checksum: 'b3216f00d4bd034a3c21af9f084772da4195e07b29c10ef64704c2d97dd021ab', signature: 'Ed25519 · verified', filename: 'inferion-worker_0.8.3-dev_amd64.deb' },
  { version: '0.8.3-dev', channel: 'Development', released: 'Nov 21, 2026', size: '81.4 MB', format: 'AppImage', platform: 'Linux', checksum: 'a6c12c7f49d0f8723b2d8b11e4e40bb2862aec1801bd1bb13433f2d3cfa0449e', signature: 'Ed25519 · verified', filename: 'Inferion-Worker-0.8.3-dev-x86_64.AppImage' },
  { version: '0.8.3-dev', channel: 'Development', released: 'Nov 21, 2026', size: '22.8 MB', format: 'Headless CLI', platform: 'Linux', checksum: 'dd098ba5412fab466ace51f00ea635e72088fa8c60211e5f', signature: 'Ed25519 · verified', filename: 'inferion-worker_0.8.3-dev_linux_amd64.tar.gz' },
]

export const workerGpus: WorkerGpu[] = [
  { id: 'GPU-0a7f…9b2d', name: 'GeForce RTX 5090', vendor: 'NVIDIA', memory: 32, allocated: 22.4, utilization: 72, temperature: 64, runtime: 'CUDA 12.8' },
  { id: 'GPU-5b11…803a', name: 'Radeon RX 7900 XTX', vendor: 'AMD', memory: 24, allocated: 14.2, utilization: 48, temperature: 58, runtime: 'Vulkan 1.4' },
]

export const workerModels: WorkerModel[] = [
  { name: 'Qwen3-4B-Instruct-2507', quant: 'Q4_K_M', size: '3.2 GB', state: 'Ready', progress: 100, speed: '—', remaining: '—' },
  { name: 'Qwen2.5-Coder-7B', quant: 'Q5_K_M', size: '5.8 GB', state: 'Ready', progress: 100, speed: '—', remaining: '—' },
  { name: 'DeepSeek-R1-Distill-14B', quant: 'Q4_K_M', size: '9.1 GB', state: 'Downloading', progress: 68, speed: '42.6 MB/s', remaining: '2.9 GB' },
]

export const workerJobs: WorkerJob[] = [
  { id: 'job_8f2a91', model: 'Qwen3-4B-Instruct-2507', status: 'Streaming', tokens: 1284, speed: '82 tok/s', elapsed: '00:04' },
  { id: 'job_8f2a74', model: 'Qwen2.5-Coder-7B', status: 'Queued', tokens: 0, speed: '—', elapsed: '00:00' },
  { id: 'job_8f2a52', model: 'Qwen3-4B-Instruct-2507', status: 'Completed', tokens: 2091, speed: '74 tok/s', elapsed: '00:12' },
]

export const workerActivity: WorkerActivity[] = [
  { id: 'ev1', title: 'Connected to Inferion network', detail: 'Secure control channel established · 18 ms', time: 'Today, 09:41:08', tone: 'success' },
  { id: 'ev2', title: 'Model download resumed', detail: 'DeepSeek-R1-Distill-14B · 42.6 MB/s', time: 'Today, 09:38:14', tone: 'info' },
  { id: 'ev3', title: 'GPU telemetry updated', detail: '2 devices detected · CUDA and Vulkan ready', time: 'Today, 09:37:52', tone: 'success' },
  { id: 'ev4', title: 'Worker runtime verified', detail: 'Signature verified · Ed25519', time: 'Today, 09:37:49', tone: 'success' },
]
