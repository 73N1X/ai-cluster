export type WorkerStatus = 'Online' | 'Busy' | 'Degraded' | 'Offline'
export type GPU = { id: string; model: string; vendor: 'NVIDIA' | 'AMD'; worker: string; vram: number; used: number; utilization: number; temperature: number; backend: string; status: WorkerStatus; loadedModel: string }
export type Worker = { id: string; hostname: string; region: string; status: WorkerStatus; gpus: number; uptime: string; latency: number; version: string }

export const workers: Worker[] = [
  { id: 'wrk_01J8X4K2', hostname: 'atlas-gpu-01', region: 'us-west-2 · Oregon', status: 'Busy', gpus: 4, uptime: '18d 06h', latency: 18, version: '0.8.3-dev' },
  { id: 'wrk_01J8X4M9', hostname: 'eu-forge-02', region: 'eu-central-1 · Frankfurt', status: 'Online', gpus: 2, uptime: '42d 11h', latency: 34, version: '0.8.3-dev' },
  { id: 'wrk_01J8X4Q1', hostname: 'render-node-07', region: 'us-east-1 · Virginia', status: 'Online', gpus: 3, uptime: '9d 02h', latency: 12, version: '0.8.3-dev' },
  { id: 'wrk_01J8X4R6', hostname: 'edge-box-14', region: 'ap-southeast-1 · Singapore', status: 'Degraded', gpus: 1, uptime: '2d 19h', latency: 142, version: '0.8.2-dev' },
  { id: 'wrk_01J8X4T3', hostname: 'lab-rtx-09', region: 'us-west-1 · California', status: 'Offline', gpus: 2, uptime: '—', latency: 0, version: '0.8.3-dev' },
]

export const gpus: GPU[] = [
  { id: 'GPU-0a7f…9b2d', model: 'GeForce RTX 5090', vendor: 'NVIDIA', worker: 'atlas-gpu-01', vram: 32, used: 24.6, utilization: 87, temperature: 68, backend: 'CUDA 12.8', status: 'Busy', loadedModel: 'Qwen3-4B-Instruct-2507' },
  { id: 'GPU-1c4d…02e1', model: 'GeForce RTX 4090', vendor: 'NVIDIA', worker: 'atlas-gpu-01', vram: 24, used: 18.2, utilization: 64, temperature: 62, backend: 'CUDA 12.8', status: 'Busy', loadedModel: 'Qwen2.5-Coder-7B' },
  { id: 'GPU-3e92…fc18', model: 'GeForce RTX 5080', vendor: 'NVIDIA', worker: 'eu-forge-02', vram: 16, used: 2.1, utilization: 12, temperature: 44, backend: 'CUDA 12.8', status: 'Online', loadedModel: '—' },
  { id: 'GPU-5b11…803a', model: 'Radeon RX 7900 XTX', vendor: 'AMD', worker: 'render-node-07', vram: 24, used: 16.8, utilization: 72, temperature: 71, backend: 'Vulkan 1.4', status: 'Busy', loadedModel: 'Qwen3-4B-Instruct-2507' },
  { id: 'GPU-97a0…d421', model: 'Radeon RX 9070 XT', vendor: 'AMD', worker: 'edge-box-14', vram: 16, used: 8.4, utilization: 39, temperature: 56, backend: 'Vulkan 1.4', status: 'Degraded', loadedModel: '—' },
  { id: 'GPU-83cf…17b0', model: 'GeForce RTX 3080 Ti', vendor: 'NVIDIA', worker: 'lab-rtx-09', vram: 12, used: 0, utilization: 0, temperature: 0, backend: 'CUDA 12.6', status: 'Offline', loadedModel: '—' },
]

export const modelList = [
  { name: 'Qwen3-4B-Instruct-2507', family: 'Qwen 3', params: '4B', quant: 'Q4_K_M', vram: '3.2 GB', workers: 4, state: 'Installed' },
  { name: 'Qwen2.5-Coder-7B', family: 'Qwen 2.5', params: '7B', quant: 'Q5_K_M', vram: '5.8 GB', workers: 3, state: 'Installed' },
  { name: 'DeepSeek-R1-Distill-14B', family: 'DeepSeek R1', params: '14B', quant: 'Q4_K_M', vram: '9.1 GB', workers: 0, state: 'Available' },
  { name: 'Llama-3.3-70B-Instruct', family: 'Llama 3', params: '70B', quant: 'Q3_K_S', vram: '29 GB', workers: 0, state: 'Available' },
]

export const jobs = [
  { id: 'req_01J9F8…7W2K', model: 'Qwen3-4B-Instruct-2507', worker: 'atlas-gpu-01', gpu: 'RTX 5090', status: 'Streaming', tokens: '1,284', speed: '82 tok/s', age: '2s ago' },
  { id: 'req_01J9F8…5A1M', model: 'Qwen2.5-Coder-7B', worker: 'eu-forge-02', gpu: 'RTX 5080', status: 'Running', tokens: '642', speed: '61 tok/s', age: '8s ago' },
  { id: 'req_01J9F7…3C9P', model: 'Qwen3-4B-Instruct-2507', worker: 'render-node-07', gpu: 'RX 7900 XTX', status: 'Completed', tokens: '2,091', speed: '74 tok/s', age: '24s ago' },
  { id: 'req_01J9F7…8D4Q', model: 'Qwen2.5-Coder-7B', worker: 'atlas-gpu-01', gpu: 'RTX 4090', status: 'Queued', tokens: '—', speed: '—', age: '31s ago' },
]

export const activity = [
  { text: 'Worker atlas-gpu-01 completed model health check', time: 'Just now', tone: 'green' },
  { text: 'Inference request routed to eu-forge-02', time: '2 min ago', tone: 'blue' },
  { text: 'New worker edge-box-14 joined the network', time: '18 min ago', tone: 'green' },
  { text: 'Runtime catalog signature verified · v12', time: '1 hour ago', tone: 'gray' },
]
