# Reka for Obsidian

Publish selected Markdown notes, practice spoken recall, and open the original
source alongside grounded feedback. The plugin never modifies your local notes.
The hosted build targets `https://reka.aleemk.in`. Requires Obsidian 1.11.4+.

## Install

Download the plugin release ZIP and verify its SHA-256 checksum. Extract `reka/`
into `<vault>/.obsidian/plugins/` so `main.js`, `manifest.json` and `styles.css`
are directly inside `.obsidian/plugins/reka/`. Enable Reka in community plugins.

1. Settings → Reka → Sign in with Google. Complete the browser flow and allow
   it to reopen the initiating Obsidian vault.
2. Connect this vault; reuse its existing Reka connection on a second device.
   Signing in/connecting sends no note text.
3. Choose included/excluded folders, Review and publish, inspect the list, confirm.
4. Use **Reka: Practice your vault** or **Practice current note**, then Start
   practice. Extraction/questions finish in the background; an empty queue can
   mean content is still processing or no review is currently due.

## Practice

Read the question or select Read aloud. Choose an installed local voice in
Speech settings; remote voices require explicit consent because they may send
text to their provider. Stop playback before recording. Record, stop, preview
or rerecord, then submit. The backend transcribes and grades; feedback and source
links appear under Recent answers. Accepted work keeps processing independently.

Reopening practice restores the same unanswered question.
Closing the view does not grade it. Skip explicitly resolves that attempt without
a review. If another note has an unfinished question, Continue it or Skip to switch.
A lost upload response is checked against backend status before retrying. An
interrupted upload may need explicit recovery after the dispatch deadline plus
the ten-minute server recovery window; a recording lost to process termination
must be recorded again. Unsent recordings are never saved in plugin settings.

Recording is supported while the view is open and foregrounded. Backgrounding
stops it, and closing/unloading releases device resources and discards unsent
media. No locked-screen or continuous hands-free behavior is promised. Permission
denial/no microphone/no voice leave visible text and clear errors.

Settings → Reka → Learning settings updates retention, transcription language and
time zone. Practice's Billing button opens the existing authenticated browser
portal for balance, prices, usage, receipts and payments. Browser checkout success
alone does not credit an account; server verification is authoritative.

## Publishing and privacy

- Includes/excludes are case-sensitive vault-relative folders. Excludes win.
  Attachments, hidden files, empty files and notes over 5,000,000 UTF-8 bytes are skipped.
- `reka: false` properties or `#reka/ignore` prevent upload; legacy opt-outs remain
  recognized. Opting out does not erase earlier published content.
- Publishing sends selected Markdown, original paths, modification times and
  vault metadata. New enrollment is configurable; existing enrollment is preserved.
- Only acknowledged notes receive local receipts. Response-loss reconciliation,
  content hashes, bounded batches, rename handling and stale-preview protection
  prevent silent conflicts or destructive full-vault manifests.
- Archiving requires a separate explicit review toggle. Automatic publishing and
  automatic archiving are off initially. Archives retain server learning history
  and do not remove local files. Another device's unrelated notes are not archived.
- Session tokens and PKCE verifiers use Obsidian SecretStorage. Ordinary settings
  contain scope/receipt metadata, lightweight account/vault-scoped attempt IDs and
  voice preferences; no provider keys, raw recordings or transcripts.

This plugin does not implement Obsidian file sync. Keep source files available
through your usual file-sync method. Runtime code uses no Node/Electron API, but
microphone/TTS and browser return still require actual-device verification.
Desktop and Android are the intended validation targets; iOS is unverified.

## Build and check

```sh
npm ci
npm run build
npm test
npm run test:core
npm run package
```

Packaging also uses Python's standard-library ZIP helper. Artifacts are
`dist/reka/`, `dist/reka-obsidian.zip` and `dist/SHA256SUMS`. Source/tests/lockfile
belong in Git; dependencies, bundles and local `data.json` do not.

For local fake-provider development see [Development](../docs/DEVELOPMENT.md).
Use `REKA_BASE_URL=https://localhost:8443 npm run dev` and trust the development
CA. Hosted release builds must use the ordinary production origin.

## Server requirements

Deploy the new Core/Inference runtime and forward migrations before using voice
practice. Configure the exact native client binding:

```json
{"client_id":"obsidian","redirect_uris":["obsidian://reka/auth"]}
```

Google uses the server web-client HTTPS callback at
`/api/v1/auth/google/callback`. Keep S256 PKCE, callback-state validation, native
grants and single-use `/api/v1/auth/exchange`; they are required by this plugin.
The publishing capability check still protects enrollment against older servers.
See [API](../docs/API.md), [deployment](../docs/DEPLOYMENT.md) and
[validation](docs/VALIDATION.md).
