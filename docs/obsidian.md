# Obsidian Plugin Documentation (`reka-obsidian`)

The **Reka Obsidian Plugin** connects your local markdown vault to the Reka spoken recall and spaced repetition backend. It runs seamlessly on both Obsidian Desktop (macOS, Linux, Windows) and Obsidian Mobile (iOS, Android).

---

## 1. Plugin Architecture

```mermaid
graph TD
    subgraph ObsidianApp ["Obsidian Core Application"]
        AppVault["Vault & File Watchers<br/>(create, modify, rename, delete)"]
        Ribbon["Ribbon & Command Palette"]
        SecretStorage["app.secretStorage<br/>(Secure Key Vault)"]
    end

    subgraph Plugin ["Reka Plugin Components"]
        Main["RekaPlugin (Plugin Entry)"]
        Sync["VaultSync<br/>(PouchDB Engine)"]
        Practice["PracticeView<br/>(Item Cards & Audio Flow)"]
        AudioRec["Recorder<br/>(MediaRecorder API)"]
        AudioPlay["Speaker<br/>(AudioContext / Audio Element)"]
        ChatModal["FollowUpChat Modal<br/>(SSE Streaming)"]
        ChatGPTConn["ChatGPTConnection<br/>(PKCE OAuth Flow)"]
        Settings["RekaSettingsTab<br/>(UI Configuration)"]
    end

    subgraph LocalStorage ["Local State"]
        IndexedDB[("IndexedDB / WebSQL<br/>PouchDB Local Replicas")]
        DataJSON["data.json<br/>(Settings & Receipts)"]
    end

    subgraph Backend ["Remote Reka Gateway"]
        CouchSync["/api/v1/vaults/{id}/sync"]
        RestAPI["/api/v1/... (Practice, Audio, AI)"]
    end

    AppVault --> Main
    Ribbon --> Main
    Main --> Settings
    Main --> Practice
    Practice --> AudioRec
    Practice --> AudioPlay
    Practice --> ChatModal
    Main --> Sync
    Main --> ChatGPTConn
    
    Sync <--> IndexedDB
    Main <--> DataJSON
    Main <--> SecretStorage
    
    Sync <-->|PouchDB Replication| CouchSync
    Main <-->|REST & SSE| RestAPI
```

---

## 2. Synchronization Engine (`VaultSync`)

The synchronization engine enables offline-first Markdown replication without data loss:

### 2.1 PouchDB to CouchDB Bridge
- **Local Store**: Embedded `pouchdb-browser` database instance named:
  ```
  reka-<ownerId>-<vaultId>-<installationId>
  ```
- **Remote Store**: Proxied CouchDB endpoint provided by `RekaApi.replicationFetch()`:
  ```
  https://<domain>/api/v1/vaults/<vaultId>/sync
  ```
- **Marker Document**: A `.reka.json` file in vault root stores the active connection:
  ```json
  {
    "engine": "couchdb",
    "vault_id": "4b684cb6-3f19-4cb5-b467-fba2ebbb99e3",
    "owner_id": "01JMB36P..."
  }
  ```

### 2.2 Change Detection & Debouncing
- Listens to Obsidian file events: `create`, `modify`, `delete`, and `rename`.
- File edits are debounced by `10,000 ms` (`SYNC_QUIET_MS`) to avoid redundant synchronizations while typing.
- Notes exceeding `5,000,000` bytes (5 MB) are safely skipped to stay within database and LLM budget limits.

### 2.3 Rename & Move Tracking
When a note is renamed or moved within Obsidian:
1. An event listener catches `app.vault.on('rename')`.
2. The old and new paths are queued in `binding.renames`.
3. The sync engine maps the change to preserve note identity (`note_id`), preventing the note from being archived and re-created as a duplicate.

### 2.4 Conflict Resolution
If a document experiences concurrent edits across devices:
- CouchDB records revision branches (`_conflicts`).
- When syncing, `VaultSync` materializes conflicting versions into a separate file named:
  ```
  <NoteTitle> (Conflict <RevID>).md
  ```
  or inside `Reka Conflicts/` if the path length exceeds limits. Both versions are safely preserved for the user to review.

---

## 3. Practice & Spoken Recall Workflow

The practice experience lives in `PracticeView` (`reka-practice`), accessible via the ribbon microphone icon or command palette:

```mermaid
stateDiagram-v2
    [*] --> Idle: Open Practice View
    Idle --> LoadingCandidate: Fetch Next Question
    LoadingCandidate --> QuestionPresented: Candidate Found
    LoadingCandidate --> VaultComplete: No Due Cards
    
    QuestionPresented --> Recording: Click 'Record Answer' (Spacebar)
    Recording --> Uploading: Click 'Finish' (Spacebar)
    Recording --> QuestionPresented: Cancel Recording
    
    Uploading --> Transcribing: R2 upload confirmed by the API
    Transcribing --> QuestionPresented: Re-record after a terminal recording failure
    Transcribing --> Evaluating: Transcript Ready
    Evaluating --> FeedbackReady: LLM Evaluation Complete
    
    FeedbackReady --> FollowUpChat: 'Ask a follow-up'
    FeedbackReady --> AudioPlayback: 'Read feedback' (TTS)
    FeedbackReady --> LoadingCandidate: Next Card
    
    VaultComplete --> [*]
```

### 3.1 Audio Recording (`Recorder`)
- Uses `navigator.mediaDevices.getUserMedia` with echo cancellation.
- Chooses optimal available audio MIME type:
  1. `audio/webm;codecs=opus`
  2. `audio/mp4`
  3. `audio/ogg;codecs=opus`
- Live Audio Waveform: An `AudioContext` and `AnalyserNode` sample incoming audio to render dynamic waveform bars while the learner speaks.

### 3.2 Spoken Feedback & TTS (`Speaker`)
- Plays back question prompts or feedback audio using Pocket TTS.
- Streams chunks from `POST /api/v1/attempts/{id}/speech` as `application/x-ndjson`.
- Configurable playback rate ($0.5\times$ to $2.0\times$) in plugin settings.

### 3.3 Follow-Up AI Tutor Chat (`FollowUpChat`)
- Learners can ask questions about why their answer was marked incomplete or explore a concept deeper.
- Opens an interactive modal dialog communicating over Server-Sent Events (`POST /api/v1/chats/{id}/messages`).
- Responses stream token-by-token in real time.

---

## 4. ChatGPT OAuth Connection Flow

Reka allows learners to connect their personal ChatGPT Plus/Team subscription directly:

```mermaid
sequenceDiagram
    autonumber
    actor User as Learner
    participant Plugin as Obsidian Plugin
    participant Gateway as reka-api
    participant Browser as System Browser
    participant OpenAI as OpenAI Auth

    User->>Plugin: Clicks 'Connect ChatGPT' in Settings
    Plugin->>Gateway: POST /api/v1/ai/connection/start
    Gateway-->>Plugin: {id, nonce, client_id, phone_host_id}
    Plugin->>Plugin: Generates PKCE code_verifier & challenge
    Plugin->>Plugin: Starts local HTTP server on 127.0.0.1:<random_port>
    Plugin->>Browser: Opens https://auth.openai.com/api/accounts/authorize
    User->>Browser: Authorizes Reka access
    Browser->>Plugin: Redirects to http://127.0.0.1:<port>/auth/callback?code=...
    Plugin->>Plugin: Closes local HTTP server
    Plugin->>OpenAI: Direct POST /api/accounts/oauth/token (Exchange code)
    OpenAI-->>Plugin: Tokens (access_token, refresh_token, id_token)
    Plugin->>Gateway: POST /api/v1/ai/connection/import (Encrypted credentials)
    Gateway-->>Plugin: Connected & Verified
```

---

## 5. UI Features & Commands

### 5.1 Command Palette Actions
- `Reka: Practice your vault`: Opens the practice view and begins testing.
- `Reka: Practice current note`: Focuses questions exclusively on the currently open markdown file.
- `Reka: Open learning progress`: Displays visual mastery breakdown (Unseen, Learning, Familiar, Mastered).
- `Reka: Sync notes now`: Triggers immediate PouchDB replication to CouchDB.
- `Reka: Sign in with Google`: Launches browser authentication.
- `Reka: Download a vault from Reka`: Clones an existing cloud vault into a clean local directory.

### 5.2 Settings Tab Options
- **Account & Session**: Displays signed-in Google account email, server connection status, and token controls.
- **ChatGPT Connection**: Connect, verify, or disconnect personal ChatGPT credentials.
- **Auto-Sync Toggle**: Enables background synchronization.
- **Speech Settings**: Choice of neural voice (`alba`, `mary`, `vera`, `anna`, `marius`, `charles`) and playback speed.
- **Visual Appearance**: Theme presets:
  - `obsidian` (matches Obsidian theme)
  - `oled` (pure pitch black)
  - `sepia` (warm reading tone)
  - `slate` (cool blue-grey)
  - `paper` (high-contrast book format)

---

## 6. Building & Distributing

### 6.1 Build Commands
```bash
cd obsidian

# Typecheck TypeScript
npm run typecheck

# Build for development with hot reload / watching
npm run dev

# Production build (typecheck + bundle minification)
npm run build

# Package release zip and SHA256 checksums
npm run package
```

### 6.2 Output Artifacts
The build produces:
- `obsidian/main.js`: Minified standalone bundle.
- `obsidian/manifest.json`: Plugin metadata for Obsidian.
- `obsidian/styles.css`: Stylesheet with CSS variables and theme rules.
- `obsidian/dist/reka-obsidian.zip`: Distributable release archive.
