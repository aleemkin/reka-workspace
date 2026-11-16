# Validation

Automated local checks cover TypeScript/bundling, 28 plugin tests, the actual
TypeScript publisher/authentication against Core with disposable PostgreSQL,
backend acquisition/submission/tenant tests and the fake-provider end-to-end flow.
Audio tests cover negotiated recording format and track release, voice consent,
binary upload identity and scope-conflict recovery data.

Actual device checks remain separate: installed Obsidian, real Google browser
return, device SecretStorage, microphone permission/recording interruption,
local/remote voices, source-note navigation and mobile foreground lifecycle.
Automated fixtures cannot establish these outcomes. No live Azure deployment,
real payment or paid provider call is implied by local checks.
