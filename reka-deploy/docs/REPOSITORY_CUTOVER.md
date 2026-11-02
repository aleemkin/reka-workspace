# Repository staging

Development stays in the root Go workspace while contracts change. The six boundaries are Core, Inference, Commerce, Contracts, Platform and Deploy; the first five contain Go modules. Deploy contains Python and configuration and has no `go.mod`.

All local builds, images and source archives include the workspace. `go.work` contains version-specific local replacements; individual module manifests do not use sibling replacements. Independent builds with `GOWORK=off` are deferred until shared modules are published.

Before publication, choose compatible releases for Contracts and Platform, replace staged `v0.0.0` requirements with published versions, publish Commerce's coordination contract, and validate consumers in isolation. Update image build contexts only after those isolated builds pass. No remote repositories or releases are created by this refactor.
