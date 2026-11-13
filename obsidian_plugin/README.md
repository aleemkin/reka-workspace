# Reka for Obsidian

Publish selected Markdown notes to your Reka account, then read and practise them in the Android app. The plugin uses the hosted backend at `https://reka.aleemk.in` and never modifies your local notes.

## Install and try it

Download the current plugin: [reka-obsidian.zip](https://reka.aleemk.in/downloads/reka-obsidian.zip).

Requires **Obsidian 1.11.4 or later**. The plugin uses Obsidian's public API and runs on desktop and mobile; an installed-app smoke test is still required on your devices.

1. Copy the built `dist/reka` directory into `<your vault>/.obsidian/plugins/reka/`. Its contents must be `main.js`, `manifest.json`, and `styles.css`, directly inside that folder. If you use a custom Obsidian configuration directory, use its `plugins` folder instead.
2. In Obsidian, enable community plugins, reload Obsidian, and enable **Reka**.
3. Open **Settings → Reka → Sign in with Google**. Use the same Google account as the Android app. Complete sign-in in your browser and allow it to reopen Obsidian. Keep the initiating vault open during sign-in.
4. Select **Connect vault**. Reuse an existing Reka vault of the same name when connecting a second device; otherwise create one. This registers vault metadata without sending note content.
5. Choose included/excluded folders. Select **Review and publish**, inspect the note list, and confirm **Publish notes**. Start with one small folder for a first test.
6. Open or refresh the Android app's library. Your vault and source content are available after upload; concept extraction and question generation continue in the background using your connected ChatGPT account and task-model settings.

The ribbon leaf and command **Reka: Review and publish notes** open the same review. **Reka: Show last publishing report** shows the latest report for the current plugin session.

If sign-in or publishing reports a server configuration/version error, follow [the backend prerequisites](#backend-prerequisites). Local secret edits do not update the running backend.

## What is published

- Original Markdown text, exact vault-relative file paths, modification times, and the local vault name. Attachments, hidden paths and non-Markdown files are excluded.
- Included folders are case-sensitive vault-relative paths, one per line. Empty includes means all Markdown notes. Excluded folders always win and include their subfolders.
- `reka: false` in YAML properties or `#reka/ignore` anywhere in the note excludes its text **before upload**. Legacy `voice-recall: false` and `#vr/ignore` are also respected. An opt-out does not erase content that was published previously; review and archive that note if appropriate.
- Notes larger than **5,000,000 UTF-8 bytes**, empty notes, and unreadable notes are skipped and reported. Skipped files are left unchanged on the server; Each accepted note must also fit your selected ChatGPT model’s measured token budget. Connect ChatGPT in the Android Account settings before publishing. Large notes upload individually.
- Newly published notes are enrolled for practice by default; that default is configurable. Existing enrollment choices in the Android app are preserved, including during simultaneous settings updates.

Nothing is uploaded by signing in. Automatic publishing is off initially and can be enabled after the first reviewed publish. Once enabled, it sends selected changes after a five-second quiet period and checks again every five minutes while Obsidian is open. Changes made while offline are reconsidered on the next run. Expired sessions require sign-in again; the backend currently issues 24-hour sessions without refresh tokens.

## Moves, removals and interrupted publishing

Online rename/move events preserve the server note ID and learning history, including folder moves and multiple moves before the next publish. Exact, unambiguous content matches also recover moves made while the plugin was closed. Edited offline moves and duplicate-content files cannot always be identified safely; they may appear as a new note plus an old path available for archiving.

Every upload uses SHA-256 comparison and bounded batches. Only acknowledged notes get local publishing receipts. A failed item stays pending; a lost response is reconciled with the server before another upload. Files changed after a review are skipped rather than sent under an old hash. A newer server revision is reported as a conflict rather than marked successful.

Manual review lists previously acknowledged paths that are now missing, opted out or outside the selected folders. **Archiving requires the separate review toggle.** Automatic archiving is a separate setting, off by default. Only this connection's acknowledged paths can be archived; the plugin never submits a destructive full-vault manifest. Unrelated notes published from another device are left alone. Archiving retains server content and learning history and never deletes local files. Restored files are protected from stale archive previews; republishing an archived note reactivates it.

The non-secret plugin `data.json` contains scope settings, account/vault IDs, acknowledged paths/hashes, and pending renames. Session tokens and PKCE verifiers use [Obsidian SecretStorage](https://docs.obsidian.md/plugins/guides/secret-storage), not `data.json`. No client secret or API token entry is required. Sign-out disables automatic publishing and revokes the current session when the backend is reachable. If offline, the locally removed server session expires within 24 hours.

## Obsidian links from Android

The Reka vault name matches the local Obsidian vault name; source paths remain unchanged. Android opens originals with `obsidian://open?vault=…&file=…`. If the vault is renamed, update its name from the plugin settings before publishing again.

The same vault and files must already be available in Obsidian on Android. Google login associates server metadata with your Reka account; this plugin does not implement Obsidian Sync, copy attachments, or distribute a vault across devices. Use your existing file-sync method for local Obsidian files.

## Backend prerequisites

Deploy a fresh Core image from this workspace, apply its updated configuration and restart Core before testing the plugin. No database migration is needed for these changes.

Core must register the following exact native client binding in `NATIVE_CLIENTS`, preserving Android/other registrations:

```json
{"client_id":"obsidian","redirect_uris":["obsidian://reka/auth"]}
```

Google OAuth uses Core's existing **web** client and its authorized HTTPS redirect:

```text
https://reka.aleemk.in/api/v1/auth/google/callback
```

The plugin uses S256 PKCE, an expiring random client state, and the single-use `/api/v1/auth/exchange` endpoint. The Google Android client ID and APK signing fingerprint are not used by the Obsidian plugin. No credentials are bundled in `main.js`.

Core must expose authenticated vault/notes APIs and the manifest response capability `preserves_enrollment: true`. The plugin checks this with an empty, non-destructive partial manifest **before** sending note manifests, content, renames or archives; older backends stop with a deployment instruction. Omitted `enrolled` in manifests preserves current preferences; explicit booleans still change enrollment. See [Core's API contract](../reka-core/docs/API_SPEC.md) and [the deployment handoff](../mobile_app/docs/DEPLOYMENT.md).

## Build and validate

Node.js 22+ and npm are required; archive packaging also uses Python 3's standard library. Obsidian itself provides the runtime API; there are no runtime npm dependencies.

```sh
cd obsidian_plugin
npm ci
npm run build
npm test
npm run package
```

`npm run dev` rebuilds `main.js` on source changes. `npm run package` produces the installable `dist/reka` directory. The release archive is `dist/reka.zip`; extract it into the vault's plugins folder so the resulting plugin path is `.obsidian/plugins/reka/manifest.json`.

The optional actual-client/Core compatibility test also needs the workspace's Go and PostgreSQL tools:

```sh
npm run test:core
```

It uses disposable PostgreSQL, the real Core HTTP router and actual TypeScript authentication/publisher code, with only upstream Google faked. It checks PKCE exchange, session restoration/logout, tenant isolation, content, opt-outs, incremental publishing, enrollment preservation, moves, explicit archiving and reactivation. It does not contact Google or the deployed backend, upload your notes, or incur provider costs.

Before normal use, test browser return/cancellation and one real Markdown upload in Obsidian, then confirm that the same account sees the source content in Android. Verify microphone/practice separately after background jobs have completed. Automated fixtures do not establish live Google consent or installed-app behavior.

Plugin sources are tracked in the workspace. Generated packages, dependencies and local credentials are excluded from source control.
