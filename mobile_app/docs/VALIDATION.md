# ChatGPT release validation — 2026-11-13

Version 1.1.0, Android build 2, production origin https://reka.aleemk.in.

| Check | Result |
|---|---|
| Full Go suite with isolated PostgreSQL schemas | Passed |
| Go race detector, personal AI service | Passed |
| go vet | Passed |
| Flutter tests | 33 passed |
| Flutter analyzer | No errors or warnings; 17 SDK deprecation notices |
| Obsidian tests/typecheck/build/package | 24 passed; package built |
| Large unbroken 5,000,000-byte tokenizer input | Passed, including memory-limited run |
| Escaped 5 MB note in ~30 MB JSON upload envelope | Passed |
| Signed APK | Built; signature matches existing RSA-4096 release identity |
| Android identity | in.aleemk.reka, version 1.1.0, code 2, min SDK 24 |
| Helm lint + Kubernetes server validation | Passed |
| Pre-upgrade encrypted database backup | Completed |
| Physical phone consent, loopback, import and inference | Pending owner interaction |
| Phone microphone and recorded-answer evaluation | Pending |
| SSH.md/advanced.md study quality, adaptive follow-up, evaluation chat | Pending |

The actual device checks are separate from mocked platform/provider tests. No
personal data reset has been performed; it is gated on the physical connection
milestone. See [the release runbook](../../docs/PERSONAL_RELEASE.md).

## Historical baseline records

The following records predate the ChatGPT implementation and are retained as
history; they do not establish validation of this release.

# Release validation — 5 November 2026

The application source is connected to Core at `https://reka.aleemk.in`; test doubles are confined to test code. This records local validation, not a live deployment or completed Google/payment consent.

| Check | Result |
| --- | --- |
| `flutter analyze` | No issues |
| `flutter test` | 31 tests pass, including both themes, narrow enlarged feedback text, content retry, PKCE, upload/restart recovery and checkout verification/concurrency |
| `flutter build apk --release` | Signed APK built; Android `apksigner verify --verbose` passes |
| `flutter build appbundle --release` | Signed bundle built; JAR signature verifies |
| `make test vet deployment-test` with disposable PostgreSQL | All backend tests, architecture checks, vet and 30 deployment tests pass |
| API/auth/worker tests with `go test -race` | Pass |
| `python3 scripts/check-standalone.py --build` | Clean source-only checkout tests and production builds pass outside the original directory |
| `make build` | All six local production binaries built |
| `git diff --check HEAD` | Pass |
| Private OAuth/signing configuration | Callback/registry bindings and 0600 file permissions verified without printing credentials |

Release artifacts are `build/app/outputs/flutter-apk/app-release.apk` and `build/app/outputs/bundle/release/app-release.aab`. Checksums are in `build/release/SHA256SUMS` relative to the app directory. Keep `.secrets/android/` and `android/key.properties` private; the source-copy validator excludes them and generated build/cache files.

The host Android emulators crashed during startup with multiple graphics/camera configurations. Consequently, installed-app behavior and microphone quality have not been verified on a working Android device. Real Google consent/browser return, an actual Obsidian file handoff and Razorpay execution remain device/operator checks after deployment. Automated provider/payment fixtures do not establish external service success.

Core has not been deployed remotely. Apply the updated private Core configuration, deploy a freshly built/pinned Core image, and restart Core using [the deployment handoff](DEPLOYMENT.md). Razorpay remains configured for **test** mode. Confirm the webhook in the provider dashboard before testing payments. No live charge was made.

The separately planned Obsidian publishing plugin is outside this mobile/frontend release. The app consumes the account-owned vault/note metadata and exposes exact source links; it does not publish or synchronize vault files.
