# Contributing to Open LLM Router

Use a feature branch, small commits, and reproducible tests. Do not
commit credentials, live config, tokens, prompt logs, or provider state.
Keep Go backend dependencies minimal and preserve third-party licenses.

Provider changes require evidence from current official model/pricing
documentation; list-only API access is not proof of free inference or key
authorization. Test pricing and pagination with local fixtures including
paid/unknown/expired entries. Unknown capabilities stay unknown unless there
is explicit evidence. Never bypass provider limits, change account identity
to gain quota, accept paid fallback, or merge mutable checkpoint aliases.

Run gofmt, go vet, go test and go test -race before PR. Inference tests are
opt-in, limited to explicitly verified free accounts and synthetic prompts.
For a bug report, include version/commit, redacted config, request ID, error
code, and a minimal reproduction without private prompt text or keys.

Do not force-push, publish releases automatically, or change main without
appropriate permission and review. Documentation must distinguish verified
observations, assumptions, mock tests and real account tests.
