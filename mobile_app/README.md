# Reka Android

Flutter Android frontend for `https://reka.aleemk.in`, retaining the nine approved Figma screens, bundled Inter font, and light/dark/system appearance. Production code uses authenticated HTTP repositories and Bloc/Cubit state. Provider doubles exist only in tests.

## Run and build

```sh
cd mobile_app
flutter pub get
flutter run -d <android-device-id>
flutter analyze
flutter test
python3 tool/prepare_android_signing.py
flutter build apk --release
flutter build appbundle --release
```

Outputs: `build/app/outputs/flutter-apk/app-release.apk` and `build/app/outputs/bundle/release/app-release.aab`. Release builds require private signing configuration and never fall back to a debug key. The signing helper preserves existing configuration. Back up `.secrets/android/` securely; the keystore and passwords are needed for future updates. Moving the workspace may require updating the private `android/key.properties` keystore path.

`REKA_BASE_URL` is an optional build-time origin override. The production default uses HTTPS and Android disallows cleartext connections. Account credentials, payment signatures, and recovery metadata never belong in Dart defines or source control.

## Available behavior

- Google browser login with independent native PKCE and callback-state validation, encrypted session storage, logout, and expiry handling. Native sessions last 24 hours; the backend currently requires signing in again after expiration.
- Account-owned vaults, paginated note/concept reads, search, filters, sorting, Markdown content and related-note links. Content and concept analysis come from Core; the separate Obsidian plugin owns publishing and synchronization.
- Exact-file Obsidian links using the synced vault name and source path. The vault must also be available in Obsidian on the Android device.
- Real microphone recording as mono 16 kHz WAV, rerecord/discard, raw-audio upload, source-note practice, and continuous questions while accepted answers are evaluated independently. Recording stops before the backend's five-minute limit. Transcripts appear after submission.
- Persisted feedback, status polling while foregrounded, accepted-submission recovery after restart, server rubric evidence and review intervals, and evaluation disputes. A lost next-question response never reuploads an accepted answer. Unsent recordings are discarded on exit; a process death before acceptance may require recording again.
- Server analytics, forecasts and recent review history (up to 100 loaded entries), with measured values instead of demo charts.
- Server-backed learning/model preferences; local per-account daily goal and persisted appearance.
- Phone-only ChatGPT connection/reconnection through system-browser loopback OAuth; the VM owns refresh tokens. Four checked model/reasoning controls replace wallet controls.
- Independent Markdown study material, concept-specific practice, source links and seven-day concept/evaluation explanation chats.

There is no vault creation/upload flow or API-key setting in the mobile app.

## Deployment and validation

See [the release validation record](docs/VALIDATION.md) for completed checks and remaining device verification. Follow [the deployment handoff](docs/DEPLOYMENT.md) for OAuth registration, the server release, signing, and device checks. [Content and Obsidian behavior](docs/CONTENT_AND_OBSIDIAN.md) describes source links. [Figma references](docs/FIGMA_IMPLEMENTATION.md) document the visual baseline; old design-preview images are historical UI artifacts.

Tests cover PKCE binding, token expiry, tenant response mapping, pagination, accepted-upload recovery, restart reconciliation, checkout identity/idempotency/verification, and both themes. Android installation and hardware behavior require a separate device smoke test. Real Google consent, an actual user's Obsidian vault, and Razorpay payment execution require account/device interaction; automated provider fixtures do not establish those external outcomes.

Client sources are tracked. Toolchains, generated builds, local signing properties and private keystores are ignored. See [personal release validation and reset gates](../docs/PERSONAL_RELEASE.md).
