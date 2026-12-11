# Miru

- For delegated work, use `openrouter/deepseek/deepseek-v4.1-flash-1017-zdr` with the project routing in `.opencode/opencode.jsonc`. Keep zero data retention enabled: Sail Research first, then Tenstorrent and Cloudflare. Do not silently fall back to another model or non-ZDR endpoint.
- Use CodeGraph first when exploring indexed code.
- Archive OpenSpec changes together after the entire target release passes acceptance, not after each ticket.
