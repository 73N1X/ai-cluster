# Security policy

Inferion is experimental infrastructure. No production support or security response SLA is currently promised.

## Reporting a vulnerability

Use [GitHub private vulnerability reporting](https://github.com/73N1X/ai-cluster/security/advisories/new) if it is enabled. If unavailable, contact the repository maintainer privately to arrange a secure reporting channel. Do not post exploit details, secrets, or affected deployment endpoints in public issues.

Include the affected revision, component, impact, prerequisites, reproducible steps using an authorized test environment, and any proposed mitigation. Please coordinate disclosure with the maintainer and avoid testing against systems you do not have permission to assess.

## Trust boundaries

Workers process inference inputs and may see plaintext prompts, source code and tool definitions. Use trusted workers and avoid submitting secrets or sensitive data. Transport encryption and artifact signatures do not provide confidential computing or guarantee tenant isolation.

Report issues involving enrollment, authentication, authorization, scheduling, signed artifacts, updates, model/runtime downloads, request validation, or data leakage.

Never include private keys or live credentials in reports. If a credential is exposed, revoke or rotate it promptly.
