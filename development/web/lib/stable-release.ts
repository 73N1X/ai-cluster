export const stableRelease = {"filename": "InferionSetup.exe", "workerVersion": "0.8.11", "sequence": 2, "size": 11692302, "sha256": "c8ab13143fefc00031a5032fddd0aa6bf7cf8faf6c049fbed3a07b880c0bff7f"} as const
export function stableReleaseAvailable() { return process.env.INFERION_STABLE_PUBLISHED === "1" }
