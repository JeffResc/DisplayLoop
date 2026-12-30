# Changelog

## [1.0.7](https://github.com/JeffResc/DisplayLoop/compare/v1.0.6...v1.0.7) (2026-12-30)


### Miscellaneous

* **renovate:** batch non-major updates into one weekly pull request ([684a2fd](https://github.com/JeffResc/DisplayLoop/commit/684a2fd9063e7a745bb6080ff865120cd7f72e14))
* **renovate:** batch non-major updates into one weekly pull request ([4dd9f96](https://github.com/JeffResc/DisplayLoop/commit/4dd9f96c724d85929ac95c83f1816f071aa53dc6))

## [1.0.6](https://github.com/JeffResc/DisplayLoop/compare/v1.0.5...v1.0.6) (2026-12-29)


### Bug Fixes

* harden VNC, uploads and hostname checks ([7fb691a](https://github.com/JeffResc/DisplayLoop/commit/7fb691abcd7ec9c5beb88c56dee26e59938b60b6))
* keep x11vnc on loopback, check origins before starting it, validate off-hours uploads and reject unknown hostnames ([4d6d450](https://github.com/JeffResc/DisplayLoop/commit/4d6d450c30cf256cde8d54c9a4971485a6939288))
* refuse the VNC preview proxy a loopback port it does not own ([0b25465](https://github.com/JeffResc/DisplayLoop/commit/0b254652c0ca708f0f9e0a2e43dfa120ca6ca78a))
* refuse the VNC preview proxy a loopback port it does not own ([665f2e0](https://github.com/JeffResc/DisplayLoop/commit/665f2e0111b69607e8888a2f6201298a21ebdcdc))
* reject video uploads that are playlists or movie references ([8c718ef](https://github.com/JeffResc/DisplayLoop/commit/8c718ef88b173ee45d0bf93a12f82f22e1477d56))
* reject video uploads that are playlists or movie references ([1f945e8](https://github.com/JeffResc/DisplayLoop/commit/1f945e86641921b2aaf2f9a65fedddcfd52ed336))
* reject video uploads without a video signature and keep off-hours files out of VLC ([ba17e6f](https://github.com/JeffResc/DisplayLoop/commit/ba17e6f749a5aa5b7bddbcbeb9f22b01f899fe27))
* reject video uploads without a video signature and keep off-hours files out of VLC ([bfc6e57](https://github.com/JeffResc/DisplayLoop/commit/bfc6e574033987584fdd27d9c815734f049b1728))

## [1.0.5](https://github.com/JeffResc/DisplayLoop/compare/v1.0.4...v1.0.5) (2026-12-29)


### Bug Fixes

* **display:** restore saved screen positions before starting players ([66e47c3](https://github.com/JeffResc/DisplayLoop/commit/66e47c3bceee814618ab10f6034aade655557ab3))
* **display:** restore saved screen positions before starting players ([6ef97b5](https://github.com/JeffResc/DisplayLoop/commit/6ef97b57ea206a1a96536359e20b63e85450efe5))
* **display:** turn on displays at the refresh rate of the others ([fd19846](https://github.com/JeffResc/DisplayLoop/commit/fd198463143cac37489385607cd5234bdf9c0f85))
* **display:** turn on displays at the refresh rate of the others ([d313560](https://github.com/JeffResc/DisplayLoop/commit/d313560b38845cf004523cb97fcc14f2a09b20c5))
* hide the mouse pointer and make the live preview view-only ([fd5a440](https://github.com/JeffResc/DisplayLoop/commit/fd5a4409e304caa1b77ee6cf7add96c3de86ee29))
* hide the mouse pointer over images and make the live preview view-only ([933c390](https://github.com/JeffResc/DisplayLoop/commit/933c390a1fb0499eb002349b0c32366e9801c9e1))
* recover from display changes, hangs and crashes ([ce69432](https://github.com/JeffResc/DisplayLoop/commit/ce694327125ec09e205c13777192d2aa63dfa8dc))
* recover from display changes, hangs and crashes, and add chaos tests ([595871c](https://github.com/JeffResc/DisplayLoop/commit/595871cf7c5d95938aa6d92f29ad8f38d472dd79))
* **server:** send X-Frame-Options and X-Content-Type-Options ([2203e28](https://github.com/JeffResc/DisplayLoop/commit/2203e2802202ef685af8e292744c4ec5072b3a80))
* **server:** send X-Frame-Options and X-Content-Type-Options on every response ([0c71b53](https://github.com/JeffResc/DisplayLoop/commit/0c71b5360e00b5abd40f0ed30e8f57fe34f8c2db))
* **status:** encode an empty screen list as [] ([24f1501](https://github.com/JeffResc/DisplayLoop/commit/24f1501cd816c2d1a5ffaacd26a2a3bbecf6eebc))
* **status:** encode an empty screen list as [] so the dashboard script does not throw ([b27e3f6](https://github.com/JeffResc/DisplayLoop/commit/b27e3f60fdcfd8c4509a51531ca713808e8b1167))
* **ui:** ask for confirmation before applying settings to all screens ([3840b6a](https://github.com/JeffResc/DisplayLoop/commit/3840b6a383009b83f1117bcf6f0a279d76311989))
* **ui:** ask for confirmation before applying settings to all screens ([29e1cf4](https://github.com/JeffResc/DisplayLoop/commit/29e1cf488943127bd507e0b7c86845530bc10523))
* **ui:** make forms, dialogs and text accessible ([c1e85ec](https://github.com/JeffResc/DisplayLoop/commit/c1e85ec27f7484a6b3c5be2261aea99cdd0ef1ee))
* **ui:** make forms, dialogs and text accessible by keyboard, screen reader and contrast ([1313bbe](https://github.com/JeffResc/DisplayLoop/commit/1313bbedccf54c1d939f65524affff59d40be68f))
* **ui:** serve CSS and JavaScript from the binary ([0c4744b](https://github.com/JeffResc/DisplayLoop/commit/0c4744bacacb9c09c9b226bc4a243d221f971ebf))
* **ui:** serve CSS and JavaScript from the binary instead of third-party CDNs ([ff4a652](https://github.com/JeffResc/DisplayLoop/commit/ff4a652d75ca6f00fec1092cbc7378b12bd90c83))
* **upload:** enforce the 500 MB upload limit ([b393608](https://github.com/JeffResc/DisplayLoop/commit/b393608814b048e1877a7189118a75f0c1314bac))
* **upload:** enforce the 500 MB upload limit and buffer large uploads on disk ([ae520fa](https://github.com/JeffResc/DisplayLoop/commit/ae520fa17ccd6692bf8b4fca5f13f66722d08e2b))


### Miscellaneous

* merge main into fix/display-robustness ([b03791d](https://github.com/JeffResc/DisplayLoop/commit/b03791d278c6a6de67a474dec6aef522b1c5cf6e))

## [1.0.4](https://github.com/JeffResc/DisplayLoop/compare/v1.0.3...v1.0.4) (2026-12-20)


### Bug Fixes

* **deps:** update dependency golangci/golangci-lint to v2.16.0 ([#54](https://github.com/JeffResc/DisplayLoop/issues/54)) ([6072035](https://github.com/JeffResc/DisplayLoop/commit/6072035515d9026e2b809721ebe2e3c7eeb8a20d))
* **deps:** update go module directive to v1.27.5 ([#53](https://github.com/JeffResc/DisplayLoop/issues/53)) ([f7b1bab](https://github.com/JeffResc/DisplayLoop/commit/f7b1bab5ad3c99ed38d8ce03ffdcf62d6e671478))
* **deps:** update golangci/golangci-lint-action action to v10 ([ea73486](https://github.com/JeffResc/DisplayLoop/commit/ea734867f07e72779fb94d92c8182868c2e0e3f1))
* **deps:** update golangci/golangci-lint-action action to v10 ([5b58f0f](https://github.com/JeffResc/DisplayLoop/commit/5b58f0f53b12ee01744baa90d53a3e8321cd25f7))
* **deps:** update module modernc.org/sqlite to v1.64.0 ([#52](https://github.com/JeffResc/DisplayLoop/issues/52)) ([c887e60](https://github.com/JeffResc/DisplayLoop/commit/c887e60f0e1e6f30aa6782655aa1ecf147870d5b))


### Miscellaneous

* **renovate:** automerge non-major updates once CI passes ([49e3b3d](https://github.com/JeffResc/DisplayLoop/commit/49e3b3df5e2393063f331e6f7dc0483b98f6ac5e))
* **renovate:** automerge non-major updates once CI passes ([2720cf9](https://github.com/JeffResc/DisplayLoop/commit/2720cf9ca4da7a6cb267907fca07b4cf2347a48b))
* **renovate:** copy the automerge rules in instead of extending nix-common ([f71c00e](https://github.com/JeffResc/DisplayLoop/commit/f71c00e3b5fdeaba4046c85ab6f3960f3e4c6aa4))
* **renovate:** copy the automerge rules in instead of extending nix-common ([27dc57a](https://github.com/JeffResc/DisplayLoop/commit/27dc57a3b22f6ea06d310cc951d161d7e4328d1f))

## [1.0.3](https://github.com/JeffResc/DisplayLoop/compare/v1.0.2...v1.0.3) (2026-11-13)


### Bug Fixes

* **deps:** update go module directive to v1.27.4 ([bca376e](https://github.com/JeffResc/DisplayLoop/commit/bca376e2a85673f1e42f9a56b3fb35fad67b4a77))
* **deps:** update go module directive to v1.27.4 ([3655a60](https://github.com/JeffResc/DisplayLoop/commit/3655a6043525e9115927d875b577a3bb9e3368e1))
* **server:** listen only on 127.0.0.1 ([6670cd8](https://github.com/JeffResc/DisplayLoop/commit/6670cd8b2b9e7667034cca7ac51cc9714f3adf2b))
* **server:** listen only on 127.0.0.1 so access goes through the cloudflared tunnel ([6a8e088](https://github.com/JeffResc/DisplayLoop/commit/6a8e08861f1ca2ebc7dc683007893ea5bddf4847))
* **server:** reject cross-origin state-changing requests ([9a227f7](https://github.com/JeffResc/DisplayLoop/commit/9a227f716125494655da53d2113ff9e50ded1fa3))
* **server:** reject cross-origin state-changing requests with http.CrossOriginProtection ([05b57ab](https://github.com/JeffResc/DisplayLoop/commit/05b57ab340deb4188ef624bb113223128bf77bd1))
* **vnc:** reject cross-origin WebSocket upgrades to the VNC proxy ([9c2990a](https://github.com/JeffResc/DisplayLoop/commit/9c2990a8b0be049e0c7b82c3c7c5c5f5af31cde1))
* **vnc:** reject cross-origin WebSocket upgrades to the VNC proxy ([784cd7c](https://github.com/JeffResc/DisplayLoop/commit/784cd7cbc3fc2d3e93f9beeec0a5f21cebb2880c))

## [1.0.2](https://github.com/JeffResc/DisplayLoop/compare/v1.0.1...v1.0.2) (2026-11-07)


### Bug Fixes

* **deps:** update go module directive to v1.27.3 ([85b4a25](https://github.com/JeffResc/DisplayLoop/commit/85b4a253a5c0ba428857b70906231c17444817ee))
* **deps:** update go module directive to v1.27.3 ([aafdf3d](https://github.com/JeffResc/DisplayLoop/commit/aafdf3dc2bffe9b568c33e9c82891534f3273f2f))
* **deps:** update module github.com/go-chi/chi/v5 to v5.5.0 ([95389dc](https://github.com/JeffResc/DisplayLoop/commit/95389dcc095c8848b3fd061d226f356d42d08d31))
* **deps:** update module github.com/go-chi/chi/v5 to v5.5.0 ([4fb21a5](https://github.com/JeffResc/DisplayLoop/commit/4fb21a5bda0c16ea0eeaadd3267d203e0c5c62fd))
* **deps:** update module modernc.org/sqlite to v1.62.0 ([ed3170c](https://github.com/JeffResc/DisplayLoop/commit/ed3170c1ea0c03ded1a4013e0b435ec12caf7473))
* **deps:** update module modernc.org/sqlite to v1.62.0 ([ec8c9af](https://github.com/JeffResc/DisplayLoop/commit/ec8c9af654338eb9436c4b6680500df0113b85ad))


### Miscellaneous

* **renovate:** bump the go directive in go.mod to the latest Go release ([5cf5b7e](https://github.com/JeffResc/DisplayLoop/commit/5cf5b7e10df16bc23478925d6dcbfd9d5b9da524))

## [1.0.1](https://github.com/JeffResc/DisplayLoop/compare/v1.0.0...v1.0.1) (2026-07-26)


### Bug Fixes

* add renovate config with conventional commit messages for release-please compatibility ([23f43b1](https://github.com/JeffResc/DisplayLoop/commit/23f43b169fb87d30761746e9a14e958307db389f))

## 1.0.0 (2026-04-03)


### Features

* apply to all screens ([8455c72](https://github.com/JeffResc/DisplayLoop/commit/8455c7242cb5b12783226a072da3ca5ca6f6b12f))
* off hours mode none ([e25423f](https://github.com/JeffResc/DisplayLoop/commit/e25423f01ecc661066517904cd187b9dde96438c))


### Bug Fixes

* configure release-please to include chore commits as releasable ([ac16899](https://github.com/JeffResc/DisplayLoop/commit/ac16899da646258e5b5ead2d8ca57a740615b70d))
* configure renovate to use fix(deps) commit prefix for release-please compatibility ([6e30368](https://github.com/JeffResc/DisplayLoop/commit/6e3036865c5c3dadd5bf6e7a7aa80c530736d31a))
* configure renovate to use fix(deps) commit prefix for release-please compatibility ([060ecf4](https://github.com/JeffResc/DisplayLoop/commit/060ecf4838cd9f8300c0f1a515dc2a321e616668))


### Miscellaneous

* **deps:** update module modernc.org/sqlite to v1.47.0 ([fb25052](https://github.com/JeffResc/DisplayLoop/commit/fb2505212e43229d831b71c4bc78217aaffe51b1))
* **deps:** update module modernc.org/sqlite to v1.48.0 ([e5cc4d7](https://github.com/JeffResc/DisplayLoop/commit/e5cc4d793ffc457a7d5e1ab5d67297372bd1762f))
* **deps:** update module modernc.org/sqlite to v1.48.0 ([d59a4d2](https://github.com/JeffResc/DisplayLoop/commit/d59a4d2cfbb03ac394d4cccb71c24843a23a054f))
