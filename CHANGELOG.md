# Changelog

## [1.3.7](https://github.com/thedavidweng/tg-drive/compare/v1.3.6...v1.3.7) (2027-01-01)


### Documentation

* say that the gui job blocks a merge ([#343](https://github.com/thedavidweng/tg-drive/issues/343)) ([adc8710](https://github.com/thedavidweng/tg-drive/commit/adc8710ed4b427aa8329b05ca4f311a1e1ae47f0))

## [1.3.6](https://github.com/thedavidweng/tg-drive/compare/v1.3.5...v1.3.6) (2026-12-31)


### Bug Fixes

* send the final stage event of a transfer ([#338](https://github.com/thedavidweng/tg-drive/issues/338)) ([7c1adb0](https://github.com/thedavidweng/tg-drive/commit/7c1adb0ad10df8939c6b1534bc88746d5eb1fe17))

## [1.3.5](https://github.com/thedavidweng/tg-drive/compare/v1.3.4...v1.3.5) (2026-12-28)


### Bug Fixes

* **ui:** remove default-state pills, nested sheet and label shifts ([b4ab99e](https://github.com/thedavidweng/tg-drive/commit/b4ab99e34d41071a9b9e594075950cdd27a942e1))

## [1.3.4](https://github.com/thedavidweng/tg-drive/compare/v1.3.3...v1.3.4) (2026-12-20)


### Performance

* decompose and batch sqlitestore writes ([#318](https://github.com/thedavidweng/tg-drive/issues/318)) ([ef83051](https://github.com/thedavidweng/tg-drive/commit/ef8305128832d4c3601d88dce440673f53e03f1e))


### Refactoring

* decompose transfer manager ([#319](https://github.com/thedavidweng/tg-drive/issues/319)) ([d726367](https://github.com/thedavidweng/tg-drive/commit/d726367a7deb262b794a3c4649c7cfe54a4ee01b))

## [1.3.3](https://github.com/thedavidweng/tg-drive/compare/v1.3.2...v1.3.3) (2026-12-10)


### Bug Fixes

* **ui:** darken the light-theme red for error text contrast ([3cb4c2a](https://github.com/thedavidweng/tg-drive/commit/3cb4c2a60aabca5a89145077c47ba2051671567d))

## [1.3.2](https://github.com/thedavidweng/tg-drive/compare/v1.3.1...v1.3.2) (2026-12-09)


### Bug Fixes

* **ui:** remove LLM UI smells ([#290](https://github.com/thedavidweng/tg-drive/issues/290)) ([2f37df1](https://github.com/thedavidweng/tg-drive/commit/2f37df139e263a3d4b63406754ae6a3e6fb8ddf4))

## [1.3.1](https://github.com/thedavidweng/tg-drive/compare/v1.3.0...v1.3.1) (2026-12-07)


### Performance

* batch prepared statements in IndexBatch, O(1) slug collision checks ([#285](https://github.com/thedavidweng/tg-drive/issues/285)) ([614df05](https://github.com/thedavidweng/tg-drive/commit/614df05db023d5511f24050f602c1cf596467ca6))
* **service:** use indexed prefix scans ([#287](https://github.com/thedavidweng/tg-drive/issues/287)) ([bbfc4a6](https://github.com/thedavidweng/tg-drive/commit/bbfc4a6a2ce1a0dfb8d716511f5737d464db4211))


### Refactoring

* add fsmodel.PathIndex, drop scanPathIndex and O(N^2) loops ([#286](https://github.com/thedavidweng/tg-drive/issues/286)) ([c9f7a3a](https://github.com/thedavidweng/tg-drive/commit/c9f7a3a7c902e1a3b310bfa0bb2cfa53eb75e66d))
* **gui:** consolidate prompt broker and emitEvent helpers ([#284](https://github.com/thedavidweng/tg-drive/issues/284)) ([986c7ca](https://github.com/thedavidweng/tg-drive/commit/986c7ca88a3801ec2e9f42a8cf91bdb93c35001b))

## [1.3.0](https://github.com/thedavidweng/tg-drive/compare/v1.2.2...v1.3.0) (2026-12-06)


### Features

* **updates:** in-app updates for td-gui with the Wails v3 updater ([#281](https://github.com/thedavidweng/tg-drive/issues/281)) ([d25d147](https://github.com/thedavidweng/tg-drive/commit/d25d1474b503b0778bb6bea0b3816b452073433e))

## [1.2.2](https://github.com/thedavidweng/tg-drive/compare/v1.2.1...v1.2.2) (2026-11-10)


### Bug Fixes

* **gui:** parse preview HTML in inert templates ([#231](https://github.com/thedavidweng/tg-drive/issues/231)) ([0cd556f](https://github.com/thedavidweng/tg-drive/commit/0cd556fcf1b3a47fdd488ac186c9e70ec21a499f))
* improve website accessibility and performance ([#219](https://github.com/thedavidweng/tg-drive/issues/219)) ([c66f27d](https://github.com/thedavidweng/tg-drive/commit/c66f27d7780938954513b5efedab524251132062))
* keep generated bindings LF on Windows ([#223](https://github.com/thedavidweng/tg-drive/issues/223)) ([057e2ab](https://github.com/thedavidweng/tg-drive/commit/057e2ab285a2c1d365bd9e7d23abd835cedd45ef))
* preserve macOS 12 build support ([#228](https://github.com/thedavidweng/tg-drive/issues/228)) ([be33529](https://github.com/thedavidweng/tg-drive/commit/be33529f7b20dc069b46ab879c680ffc8aac029e))


### Documentation

* update Homebrew release process ([#221](https://github.com/thedavidweng/tg-drive/issues/221)) ([c9e9c6e](https://github.com/thedavidweng/tg-drive/commit/c9e9c6e920b806b411c920e51f2308c67215e232))

## [1.2.1](https://github.com/thedavidweng/tg-drive/compare/v1.2.0...v1.2.1) (2026-10-29)


### Bug Fixes

* port remaining spec 53 acceptance gaps ([#217](https://github.com/thedavidweng/tg-drive/issues/217)) ([6c4a2c2](https://github.com/thedavidweng/tg-drive/commit/6c4a2c2e16d192deb64e0c45d90967296f1d6cd1))

## [1.2.0](https://github.com/thedavidweng/tg-drive/compare/v1.1.1...v1.2.0) (2026-10-29)


### Features

* **get:** stream Transfer stages under td get --events ([#206](https://github.com/thedavidweng/tg-drive/issues/206)) ([a893851](https://github.com/thedavidweng/tg-drive/commit/a89385156cebe6dc73affb2c431d9970c26cae87))
* **settings:** report restart-required keys, and apply live ones at once ([#209](https://github.com/thedavidweng/tg-drive/issues/209)) ([0fa58bc](https://github.com/thedavidweng/tg-drive/commit/0fa58bc69063b2dc72391166a68e70dec172ffce))


### Bug Fixes

* **auth:** let a new login replace one whose prompt was lost ([#212](https://github.com/thedavidweng/tg-drive/issues/212)) ([9513a45](https://github.com/thedavidweng/tg-drive/commit/9513a452772ba8f859acc62d2699f07ec3ef59c1))
* **config:** save only file-level values when a key is set ([#211](https://github.com/thedavidweng/tg-drive/issues/211)) ([1881dbd](https://github.com/thedavidweng/tg-drive/commit/1881dbdbab3c3593d8b09586e004e61c0eb0d99d))
* **gui:** count only this GUI's Transfers when asking to quit ([#213](https://github.com/thedavidweng/tg-drive/issues/213)) ([a461859](https://github.com/thedavidweng/tg-drive/commit/a461859c0085676b408223d5a0496664c4fb1244))
* **status:** report a busy Telegram session without waiting for it ([#205](https://github.com/thedavidweng/tg-drive/issues/205)) ([e51eb33](https://github.com/thedavidweng/tg-drive/commit/e51eb33f3dd7030c13e7777d929d1f52c84cb39d))
* **transfer:** report each item group's stage in album and recursive Transfers ([#210](https://github.com/thedavidweng/tg-drive/issues/210)) ([2886fc6](https://github.com/thedavidweng/tg-drive/commit/2886fc636e3abeb5be05cfc198ce399ed54b5db3))
* **transfer:** stop an expired owner reviving a Transfer, and cut cancel latency ([#202](https://github.com/thedavidweng/tg-drive/issues/202)) ([cfa7268](https://github.com/thedavidweng/tg-drive/commit/cfa72681f21684984826da095c1f24b6dc67273b))
* **ui-preview:** treat the recorded artifact as untrusted when publishing ([#199](https://github.com/thedavidweng/tg-drive/issues/199)) ([3b3c251](https://github.com/thedavidweng/tg-drive/commit/3b3c25149ce7d521491522b5fb5c3cc8f577df6b))

## [1.1.1](https://github.com/thedavidweng/tg-drive/compare/v1.1.0...v1.1.1) (2026-10-25)


### Bug Fixes

* **deps:** align react with react-dom 19.3.1 and group React updates ([#190](https://github.com/thedavidweng/tg-drive/issues/190)) ([d91d60e](https://github.com/thedavidweng/tg-drive/commit/d91d60e7543601df11f3510dbb1028fed16f53ef))
* **telegram:** bound api_id before narrowing to int ([#196](https://github.com/thedavidweng/tg-drive/issues/196)) ([e52a756](https://github.com/thedavidweng/tg-drive/commit/e52a756b81fe04b4233198277245e5a9de7dcc1f))

## [1.1.0](https://github.com/thedavidweng/tg-drive/compare/v1.0.2...v1.1.0) (2026-10-20)


### Features

* add pinned read-only WebDAV and native FUSE adapters ([7b31e99](https://github.com/thedavidweng/tg-drive/commit/7b31e99a043d4beaf1ac827b5b04cf243ef52ee1))
* add pinned read-only WebDAV and native FUSE adapters ([4887ba9](https://github.com/thedavidweng/tg-drive/commit/4887ba9c6b67757c5615c5fd84b1ad0129b34ffd))
* add read-only duplicate audit ([d6df725](https://github.com/thedavidweng/tg-drive/commit/d6df725ca7fc4dd6c4dafcd8b76aa87c4978c4f6))
* add read-only duplicate audit ([3767f75](https://github.com/thedavidweng/tg-drive/commit/3767f7589e78cb657512b6f3b6e35fdb6f40bbee))
* add recipient-owned authenticated encrypted archives ([5c2aaac](https://github.com/thedavidweng/tg-drive/commit/5c2aaac3d41f44a31985a1b239803903787e3add))
* add recipient-owned authenticated encrypted archives ([650cf29](https://github.com/thedavidweng/tg-drive/commit/650cf29e8772d67bffef7731571a8ade5f034fdf))
* bind recoverable drives to existing forum topics ([e3c446b](https://github.com/thedavidweng/tg-drive/commit/e3c446be511af78b379b691e692be39faae09a1a))
* bind recoverable drives to existing forum topics ([4cce104](https://github.com/thedavidweng/tg-drive/commit/4cce1041de2c9f949bfcb33bbe508ce49b4fefa2))
* checkpoint local filesystem content watches ([db94b4c](https://github.com/thedavidweng/tg-drive/commit/db94b4c83febc5fc98dd00677bea8cffbb32b994))
* checkpoint local filesystem content watches ([cd90c99](https://github.com/thedavidweng/tg-drive/commit/cd90c9949c39d77d8a69ea78d4d92242eebaa5e6))
* **cli:** select bound drives by local root ([#168](https://github.com/thedavidweng/tg-drive/issues/168)) ([f8ba9e2](https://github.com/thedavidweng/tg-drive/commit/f8ba9e278b9753e88d9cbf615f5729250f7d4d94))
* **dedupe:** add confirmed cleanup of verified duplicates ([#175](https://github.com/thedavidweng/tg-drive/issues/175)) ([1d3dec3](https://github.com/thedavidweng/tg-drive/commit/1d3dec38e5b5f24855bbf7ff31e4b2ab9504da6c))
* **gui:** expose confirmed recursive directory actions ([#171](https://github.com/thedavidweng/tg-drive/issues/171)) ([a7f4a5d](https://github.com/thedavidweng/tg-drive/commit/a7f4a5deb4d57d236a2a8fbecbc51f15217f22ec))
* **operations:** persist directory move progress and retry target ([#163](https://github.com/thedavidweng/tg-drive/issues/163)) ([3c4b5b2](https://github.com/thedavidweng/tg-drive/commit/3c4b5b2d186e9de541502baa2481e2a033ce5663))
* **ops:** delete indexed directories incrementally ([8905476](https://github.com/thedavidweng/tg-drive/commit/89054768e7dc7f6c67f1a84dca2fda284ff88c55))
* **ops:** delete indexed directories incrementally ([#159](https://github.com/thedavidweng/tg-drive/issues/159)) ([fcca7e5](https://github.com/thedavidweng/tg-drive/commit/fcca7e535865df16e297212855d0cead7e3aa649))
* **ops:** move indexed directories ([#157](https://github.com/thedavidweng/tg-drive/issues/157)) ([140cb1d](https://github.com/thedavidweng/tg-drive/commit/140cb1d5632e0f278ef66e285e3f85b598ceb4b7))
* persist directory delete progress ([07681c1](https://github.com/thedavidweng/tg-drive/commit/07681c1d5078529132dff12663d540c7e2802e51))
* persist directory delete progress ([d42ad88](https://github.com/thedavidweng/tg-drive/commit/d42ad8852688eccee69173ac9a9865b3a1306030))
* **service:** route operations by logical root ([9f4adcc](https://github.com/thedavidweng/tg-drive/commit/9f4adcc20f20bf5713db2acd3f16f38c4023457c))
* **service:** route operations by logical root ([2f0e4ce](https://github.com/thedavidweng/tg-drive/commit/2f0e4ce6f3808578e6eb057455cbb210fea0d57e))


### Bug Fixes

* bound watch source identity and initialize Office test dependency ([2bcc22a](https://github.com/thedavidweng/tg-drive/commit/2bcc22ae3f60cf324ec1e71822755b3350fafdf8))
* **init:** require unique remote channel identity ([#173](https://github.com/thedavidweng/tg-drive/issues/173)) ([9e34e04](https://github.com/thedavidweng/tg-drive/commit/9e34e046c2fdc615697987430e982bcb290b74d4))
* **operations:** retain directory progress on cancellation ([#164](https://github.com/thedavidweng/tg-drive/issues/164)) ([f16edcd](https://github.com/thedavidweng/tg-drive/commit/f16edcd3a8a7ae99f734b4367dc57170f679c027))
* preserve bounded forum history and diagnostic access ([48c7d41](https://github.com/thedavidweng/tg-drive/commit/48c7d414aaadfe32976a0edfa0a9bc3a4b249b29))
* preserve failed directory delete checkpoints ([b826a50](https://github.com/thedavidweng/tg-drive/commit/b826a50a8346fe9219ac05206f7ee089128cab6c))
* **service:** move local folders with directory batches ([#166](https://github.com/thedavidweng/tg-drive/issues/166)) ([3309da5](https://github.com/thedavidweng/tg-drive/commit/3309da548ad5abf235693bce243f0ba87d765d4c))
* **service:** remove local folders after directory deletion ([#165](https://github.com/thedavidweng/tg-drive/issues/165)) ([a220334](https://github.com/thedavidweng/tg-drive/commit/a220334e6c0e6162b47f204357dc611056488dae))
* **storage:** resolve bound channels by identity ([5f15e7e](https://github.com/thedavidweng/tg-drive/commit/5f15e7eecfd43d1133412f3cfb3725f3ca0b7a4a))


### Documentation

* record published v1.0.2 artifact acceptance ([#162](https://github.com/thedavidweng/tg-drive/issues/162)) ([339a1a8](https://github.com/thedavidweng/tg-drive/commit/339a1a8f8932338e7b1e687cb78df7f44d04d3c5))
* **release:** record cross-platform v1.0.2 acceptance ([#167](https://github.com/thedavidweng/tg-drive/issues/167)) ([a2fb9a0](https://github.com/thedavidweng/tg-drive/commit/a2fb9a092e2e437af5c668a516c77d668d698c37))

## [1.0.2](https://github.com/thedavidweng/tg-drive/compare/v1.0.1...v1.0.2) (2026-10-18)


### Bug Fixes

* **packaging:** make td-gui AppImage compatible with Ubuntu 22.04 ([#152](https://github.com/thedavidweng/tg-drive/issues/152)) ([0d5e663](https://github.com/thedavidweng/tg-drive/commit/0d5e6632dda7575d7f60250c3212b2a01cf9c6b6))
* **release:** measure and preserve architecture-specific assets ([9f9a380](https://github.com/thedavidweng/tg-drive/commit/9f9a380a3ba4a2b4769634af0dd626b5dd59897b))
* **release:** serialize memory-heavy cross-builds ([#150](https://github.com/thedavidweng/tg-drive/issues/150)) ([70eef86](https://github.com/thedavidweng/tg-drive/commit/70eef86231d2bc4df871f356e11524c063bbbf75))

## [1.0.1](https://github.com/thedavidweng/tg-drive/compare/v1.0.0...v1.0.1) (2026-10-17)


### Bug Fixes

* **release:** expose signing keychain to codesign ([#149](https://github.com/thedavidweng/tg-drive/issues/149)) ([39ba1a9](https://github.com/thedavidweng/tg-drive/commit/39ba1a9d30cc1e7876e5912d0eb0b89ff3362ea7))
* **release:** sign and notarize macOS artifacts ([#139](https://github.com/thedavidweng/tg-drive/issues/139)) ([0f8bae2](https://github.com/thedavidweng/tg-drive/commit/0f8bae22cfc49ea33d3b0505f9c192b1d1f72913))

## [1.0.0](https://github.com/thedavidweng/tg-drive/compare/v0.2.1...v1.0.0) (2026-10-15)


### ⚠ BREAKING CHANGES

* the cp.progress NDJSON event is removed. Consume transfer.progress instead: data.part.index replaces part and data.part.size replaces part_size.

### Features

* Ctrl-C cancels commands; loops stop between items ([#84](https://github.com/thedavidweng/tg-drive/issues/84)) ([59d0dde](https://github.com/thedavidweng/tg-drive/commit/59d0ddedd4f2d74276258e35f292bf7d52d76a65))
* every upload and download kind runs as a Transfer ([#87](https://github.com/thedavidweng/tg-drive/issues/87)) ([62edec9](https://github.com/thedavidweng/tg-drive/commit/62edec9d104d69b73ea8612b000316ddc5987c94))
* GUI channel binding, switching, and status ([#98](https://github.com/thedavidweng/tg-drive/issues/98)) ([2e366f5](https://github.com/thedavidweng/tg-drive/commit/2e366f5f11ef874944da89f72327d56a2237bd9c))
* GUI Drive tab with browsing, sheets, scan, and live sync ([#97](https://github.com/thedavidweng/tg-drive/issues/97)) ([e7cad5e](https://github.com/thedavidweng/tg-drive/commit/e7cad5e5590be686c592034097ba6d6e2cb20e9a))
* GUI Import and Maintenance tabs ([#100](https://github.com/thedavidweng/tg-drive/issues/100)) ([fb2ec0b](https://github.com/thedavidweng/tg-drive/commit/fb2ec0b90addf5ae5f610baf6e28b2415c892815))
* GUI Settings tab with secrets, theme, language, and Omarchy mode ([#92](https://github.com/thedavidweng/tg-drive/issues/92)) ([1a00c6a](https://github.com/thedavidweng/tg-drive/commit/1a00c6aa9fe9e60dcd0190dd97030cec292778ae))
* GUI setup and login with prompt events ([#94](https://github.com/thedavidweng/tg-drive/issues/94)) ([de5ede4](https://github.com/thedavidweng/tg-drive/commit/de5ede4eae2191e0c08a5da1c2d5537e2aa904a2))
* GUI Transfers tab with upload and download entry points ([#99](https://github.com/thedavidweng/tg-drive/issues/99)) ([e43ec1f](https://github.com/thedavidweng/tg-drive/commit/e43ec1f10d7b39c4e74ebfa25b69ee455c88401a))
* GUI upload and download option sheets with dry-run plan ([#102](https://github.com/thedavidweng/tg-drive/issues/102)) ([daeb841](https://github.com/thedavidweng/tg-drive/commit/daeb84114a08aca1aa71c510ba08a873fa76fc31))
* **gui:** file preview with Telegram-backed range streaming ([#123](https://github.com/thedavidweng/tg-drive/issues/123)) ([2b2cbce](https://github.com/thedavidweng/tg-drive/commit/2b2cbce5f82c7cc86cbd66ca581425ef760cffc9))
* remove the cp.progress event in favour of transfer.stage ([0f99e0e](https://github.com/thedavidweng/tg-drive/commit/0f99e0e58a1cbe443927534c52859a777ea6cdfa)), closes [#105](https://github.com/thedavidweng/tg-drive/issues/105)
* **scan:** stream NDJSON progress with --events ([4fc9389](https://github.com/thedavidweng/tg-drive/commit/4fc9389c3a08612e5260aa7da406ff9d61cda536)), closes [#27](https://github.com/thedavidweng/tg-drive/issues/27)
* Session lock and atomic session storage ([#82](https://github.com/thedavidweng/tg-drive/issues/82)) ([124f854](https://github.com/thedavidweng/tg-drive/commit/124f8542a87abe5325a9272f16aa09ec5000297e))
* single-file td cp runs as a Transfer in the shared index ([#85](https://github.com/thedavidweng/tg-drive/issues/85)) ([8fd16ae](https://github.com/thedavidweng/tg-drive/commit/8fd16ae61699cb7af284abed1b34c072b0e962a9))
* **site:** run the real GUI as a live demo ([82bfbf5](https://github.com/thedavidweng/tg-drive/commit/82bfbf52566c1c6772365e2af0308162a4666e22))
* **site:** serve the site at tg-drive.blahaj.uk ([ef23489](https://github.com/thedavidweng/tg-drive/commit/ef23489ff4b69a46e49f64170a42f0fdb6b22027))
* td transfers retry with resume from saved upload parts ([#93](https://github.com/thedavidweng/tg-drive/issues/93)) ([f320e8a](https://github.com/thedavidweng/tg-drive/commit/f320e8ad5659af670ee93726fea18c9fce73b48f))
* td transfers watch and 30-day Transfer retention ([#89](https://github.com/thedavidweng/tg-drive/issues/89)) ([46a17a0](https://github.com/thedavidweng/tg-drive/commit/46a17a0d1f1c5ddf60a47ffc7cd680a79e428507))
* td-gui desktop skeleton with a read-only Drive list ([#86](https://github.com/thedavidweng/tg-drive/issues/86)) ([3ff6e90](https://github.com/thedavidweng/tg-drive/commit/3ff6e90ca8c35afb40d2ffdd31630e6ac1c0336d))
* Transfer ownership lease, interruption, and cross-process cancel ([#88](https://github.com/thedavidweng/tg-drive/issues/88)) ([816b7b5](https://github.com/thedavidweng/tg-drive/commit/816b7b508d682fb8765d23d2860d5448942b2b4e))
* tray, single instance, quit confirmation, and keyboard access for td-gui ([#101](https://github.com/thedavidweng/tg-drive/issues/101)) ([efd2bce](https://github.com/thedavidweng/tg-drive/commit/efd2bce4223183ce71f7c1cad266544a513d6267))


### Bug Fixes

* **gui:** close the [#110](https://github.com/thedavidweng/tg-drive/issues/110) acceptance gaps ([#112](https://github.com/thedavidweng/tg-drive/issues/112)) ([eaf5d63](https://github.com/thedavidweng/tg-drive/commit/eaf5d63cf5a89490f30f97b71417e0b05ed1ab85))
* **gui:** polish the header and drive toolbar ([9b1714e](https://github.com/thedavidweng/tg-drive/commit/9b1714e4de080a34f8271bc8b69ea68a5a3e1769))
* **gui:** regenerate method bindings after module rename ([#111](https://github.com/thedavidweng/tg-drive/issues/111)) ([d769f9a](https://github.com/thedavidweng/tg-drive/commit/d769f9aa9e04bf06c9df15b909375af604b357ac))
* harden diagnostics, privacy, retries, and first-run UX for release ([4b634c6](https://github.com/thedavidweng/tg-drive/commit/4b634c6df6976186907e274ebc4ac13d867e8cb5))
* keep album inventory when replacing an album member ([ca78284](https://github.com/thedavidweng/tg-drive/commit/ca782841e165094a312f937fac67eaf108160a6d))
* keep the comment carrier when moving an album member ([d26eb4f](https://github.com/thedavidweng/tg-drive/commit/d26eb4fb46d820987be4db4d461ae597d7c684af))
* **publisher:** clean up the manifest comment when indexing fails ([71f7708](https://github.com/thedavidweng/tg-drive/commit/71f7708b5875925b63a6bc7824709e48a39f0476)), closes [#52](https://github.com/thedavidweng/tg-drive/issues/52)
* **repair:** edit captions outside the DB transaction ([f5c1e1c](https://github.com/thedavidweng/tg-drive/commit/f5c1e1c088c5a9735d69599f0c14a5b9332875e4)), closes [#51](https://github.com/thedavidweng/tg-drive/issues/51)
* report new message ids for lone saved-album members ([bcfe440](https://github.com/thedavidweng/tg-drive/commit/bcfe440d85ace4f8ba906a8302c4442064372e9e))
* **site:** show the live demo on more screens ([91c4e7c](https://github.com/thedavidweng/tg-drive/commit/91c4e7c0cb9741c3b6819cf5a32e00a0c1722aa1))
* **storage:** repair pre-release schema-version collision ([a253c33](https://github.com/thedavidweng/tg-drive/commit/a253c3389cc2f74ed87b7e146a5e9b7e10109f8a))


### Refactoring

* album-aware file record module for rm, mv, repair, replace ([320dd19](https://github.com/thedavidweng/tg-drive/commit/320dd19d0ae9ca36b794ef6488aa988b10758a6e))
* drop browser-target seams and WASM gate ([dddec22](https://github.com/thedavidweng/tg-drive/commit/dddec22520d6ccdd05c69efd4227855a3672acee))
* intent-shaped File publisher entry points ([27c4b7f](https://github.com/thedavidweng/tg-drive/commit/27c4b7f9e8c761dff3102316d6157951f22dd779))
* move file row lifecycle into sqlitestore ([b6ee6ae](https://github.com/thedavidweng/tg-drive/commit/b6ee6ae2f69d758340aa3a8734b2243a3087da36))
* observer for download, scan, adopt, repair, and import ([#83](https://github.com/thedavidweng/tg-drive/issues/83)) ([22fa42b](https://github.com/thedavidweng/tg-drive/commit/22fa42b94c15e49b98f5afbb7a1860c5840521a0))
* one upload pipeline for single, album, and import uploads ([c54aed1](https://github.com/thedavidweng/tg-drive/commit/c54aed15ea7d2da7111d12b3d5d961a3ad4fba98))
* Operation module owns locks and channel context ([6e8b92b](https://github.com/thedavidweng/tg-drive/commit/6e8b92be36e680ec2e85e6b42d67bdc99285ab89))
* per-call channel, upload options, and upload observer ([#79](https://github.com/thedavidweng/tg-drive/issues/79)) ([0f224a2](https://github.com/thedavidweng/tg-drive/commit/0f224a25a2b35bb6f553e0296f1cd7689fb0cedc))
* rename the project to tg-drive ([f709c55](https://github.com/thedavidweng/tg-drive/commit/f709c559f748060f4efa0cf9e14b35e53fe9020b))
* rename the project to tg-drive ([82419ef](https://github.com/thedavidweng/tg-drive/commit/82419ef3af4febbd38b77cf9de258cd978dab8c8))
* return typed results from service use cases ([eb4fbd0](https://github.com/thedavidweng/tg-drive/commit/eb4fbd00f63ef38a6d00e074a7dac50fc16589b3))
* service enforces confirmation gates and repair modes ([#80](https://github.com/thedavidweng/tg-drive/issues/80)) ([a2296dc](https://github.com/thedavidweng/tg-drive/commit/a2296dc2544d99a15dea4c42c15fca482af581a0))
* service owns dry-run plan, Telegram setup, config, and init choices ([#81](https://github.com/thedavidweng/tg-drive/issues/81)) ([5b8fd42](https://github.com/thedavidweng/tg-drive/commit/5b8fd4263cc544387f8e163b34cbef4e688a99d4))
* service.Open is the one composition root ([#78](https://github.com/thedavidweng/tg-drive/issues/78)) ([30ed823](https://github.com/thedavidweng/tg-drive/commit/30ed82399afa9202162c78ee713e70d0cc532810))


### Documentation

* accept ADR 0036 — the preview pipeline publishes on every GUI PR ([#103](https://github.com/thedavidweng/tg-drive/issues/103)) ([3e4ff60](https://github.com/thedavidweng/tg-drive/commit/3e4ff6068f3dc53dd2e4e14d1ce663a2b4f3ae0a))
* add the project site and refresh the README ([a1c1c48](https://github.com/thedavidweng/tg-drive/commit/a1c1c48ee77f568adc91661824e4653e5b2fede1))
* **adr:** renumber the rm stale-record ADR to 0044 ([bb7981e](https://github.com/thedavidweng/tg-drive/commit/bb7981ef064932b412bb57856105f5530d00af87))
* **adr:** renumber the scan event stream ADR to 0043 ([b46435c](https://github.com/thedavidweng/tg-drive/commit/b46435ca8afaeebe107a0601bb5d6d7c033d374c))
* ADRs and glossary for the desktop GUI and Transfers ([e158ff2](https://github.com/thedavidweng/tg-drive/commit/e158ff24f7da74bc7620aa2f36b9b35727531b66))
* **agents:** refactor instructions with progressive disclosure ([#138](https://github.com/thedavidweng/tg-drive/issues/138)) ([982b1e8](https://github.com/thedavidweng/tg-drive/commit/982b1e887d9f278c3114829a74c6aa362575fa07))

## [0.2.1](https://github.com/thedavidweng/tg-drive/compare/v0.2.0...v0.2.1) (2026-09-17)


### Bug Fixes

* keep internal paths out of modern captions ([2780831](https://github.com/thedavidweng/tg-drive/commit/2780831c15b3d0a9090160784d70caebbd4b81ad))

## [0.2.0](https://github.com/thedavidweng/tg-drive/compare/v0.1.0...v0.2.0) (2026-09-17)


### Features

* adopt native albums with one reconstructable inventory ([4303eff](https://github.com/thedavidweng/tg-drive/commit/4303eff517a61e7b5f71839f25aec14a7621d5c8))
* **cp,share:** include invite link in upload output and read existing invite ([7136dd1](https://github.com/thedavidweng/tg-drive/commit/7136dd17a1bfccc17e00a0d639d5d207efc7e890))
* import Saved Messages into the drive ([4c12f74](https://github.com/thedavidweng/tg-drive/commit/4c12f7407ff9e01546b64d920b486caec221c6d2))
* ls --json exposes stored content hash ([#31](https://github.com/thedavidweng/tg-drive/issues/31)) ([b8fec5e](https://github.com/thedavidweng/tg-drive/commit/b8fec5ef096ebc9110d8b5259caecfb401422830))
* native album uploads and discussion-thread machine records (ADR 0018) ([#34](https://github.com/thedavidweng/tg-drive/issues/34)) ([28c4a8f](https://github.com/thedavidweng/tg-drive/commit/28c4a8f215a734baa66ebee7c36c5c09c07257fe))
* production hardening — recovery correctness, wired resume, concurrency, scan scale ([47d1b7a](https://github.com/thedavidweng/tg-drive/commit/47d1b7a4b5a291adb174555b4bbc8ccf27bfb088))
* rework login flow and overhaul CLI UX from cold-user audit ([edee40a](https://github.com/thedavidweng/tg-drive/commit/edee40a457b0bdb6b5e6c1a97b493458a54fec53))
* **telegramgotd:** add proactive per-method rate limiter and channel title cache ([fe47ac8](https://github.com/thedavidweng/tg-drive/commit/fe47ac8ee349c8b9ad1e8dd76af98864609c2392))
* typed uploads with native photo kind ([#32](https://github.com/thedavidweng/tg-drive/issues/32)) ([c577439](https://github.com/thedavidweng/tg-drive/commit/c577439a406bdb9f5df4aa63261a5020d7a19c73))
* typed uploads with video presentation attributes ([#30](https://github.com/thedavidweng/tg-drive/issues/30)) ([fc677a9](https://github.com/thedavidweng/tg-drive/commit/fc677a9ddef60921907f76c47912e8eea61c8a15))


### Bug Fixes

* align product spec, contracts, schema, and complete release-readiness gaps ([68a36a2](https://github.com/thedavidweng/tg-drive/commit/68a36a2a43556aad84adaa24e6025886b1c6a736))
* **telegramgotd:** avoid VOLUME_LOC_NOT_FOUND by disabling gotd downloader verifier ([414faf3](https://github.com/thedavidweng/tg-drive/commit/414faf3e38d7ebfca224ff74dea3ea56500b469d))
* **telegramgotd:** stop dialog iteration once the target channel is resolved ([ce2e321](https://github.com/thedavidweng/tg-drive/commit/ce2e3214d0798e332bf36d9808473f943037b3d1))


### Refactoring

* extract deep modules and ports from the command layer ([36fba26](https://github.com/thedavidweng/tg-drive/commit/36fba26adfd68e50a1c5e94ccebf5e092ee9ae99))
* fix PR [#34](https://github.com/thedavidweng/tg-drive/issues/34) review findings ([#40](https://github.com/thedavidweng/tg-drive/issues/40)) ([1c49a46](https://github.com/thedavidweng/tg-drive/commit/1c49a46768a1f1f64c5be091ef171855a659550f))
* rename import to adopt; reserve import for external-chat ingest (ADR 0019) ([c0846c3](https://github.com/thedavidweng/tg-drive/commit/c0846c3ff6dbefacb51281a933ab7a5b79ecb3c9))


### Documentation

* add Diataxis user guides under docs/guides/ ([d3d717b](https://github.com/thedavidweng/tg-drive/commit/d3d717bcbc905f5d182339c03b7192af540e152d))
* drop stale plans and rewrite public docs for release ([4bcd7f4](https://github.com/thedavidweng/tg-drive/commit/4bcd7f49673b99dc9d0fff69af5d46740b785777))

## Changelog

Managed by release-please.
