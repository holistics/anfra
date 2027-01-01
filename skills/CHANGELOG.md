## [0.33.0-rc.1](https://github.com/holistics/anfra/compare/v0.32.0-rc.1...v0.33.0-rc.1) (2027-01-01)
## [0.32.0](https://github.com/holistics/anfra/compare/v0.31.0...v0.32.0) (2026-12-30)
## [0.31.0](https://github.com/holistics/anfra/compare/v0.30.0...v0.31.0) (2026-12-30)

### ⚠ BREAKING CHANGES

* check called query against data app's declared queries
* identify a app within a page by name instead of index

### Features

* check called query against data app's declared queries ([3538e4c](https://github.com/holistics/anfra/commit/3538e4c7c2cfd13b4555795fbb959723d20661f8))
* **skills:** write a Data App's declaration as data by default ([cee8b64](https://github.com/holistics/anfra/commit/cee8b64fb0923f7869ca233f2c4a845c1903dc0d))

### Bug Fixes

* setting to allow plugin exploratory queries e.g. vud on declarative apps ([700487d](https://github.com/holistics/anfra/commit/700487d081d2ff9d94dccc859009eaa2805762a1))
* **skills:** say how long a name in an app declaration can be ([11607e6](https://github.com/holistics/anfra/commit/11607e6208f200dc16484c43e9e33001f202dd6b))

### Miscellaneous Chores

* identify a app within a page by name instead of index ([4a68158](https://github.com/holistics/anfra/commit/4a6815899b5b655f6e92257151c9b4746e84caf1))
## [0.30.0](https://github.com/holistics/anfra/compare/v0.29.0...v0.30.0) (2026-12-24)

### Bug Fixes

* inform about folders losing their shares after removal ([9cb6bd5](https://github.com/holistics/anfra/commit/9cb6bd5ed4f2d656e554e44e7394d138cd468305))
## [0.29.0](https://github.com/holistics/anfra/compare/v0.28.0...v0.29.0) (2026-12-23)

### Features

* show shares_removed warning ([96aeb1f](https://github.com/holistics/anfra/commit/96aeb1fbe32386a06e0b50148aabbd696ce7d277))
* **skills:** add a skill to set up observability ([8a5d8fc](https://github.com/holistics/anfra/commit/8a5d8fcadeffb6b538a8539fda9f4946e3dd6b16))
## [0.28.0](https://github.com/holistics/anfra/compare/v0.27.0...v0.28.0) (2026-12-22)

### Features

* **skills:** say how to install and query anfra on windows ([8b3ee2a](https://github.com/holistics/anfra/commit/8b3ee2af9235d3e251b62866b6cd200156cef38c))

### Bug Fixes

* **skills:** read windows paths in the hooks as windows writes them ([7dc8d04](https://github.com/holistics/anfra/commit/7dc8d04fb4032b4f71c35da74e6c292915133540))
* **skills:** read json-escaped paths in the hooks on windows only ([2efa938](https://github.com/holistics/anfra/commit/2efa938ba5d4f4fc41725199934c87563c7cef44))
## [0.27.0](https://github.com/holistics/anfra/compare/v0.26.0...v0.27.0) (2026-12-21)

### ⚠ BREAKING CHANGES

* restrict data apps to using declared datasets only

### Features

* **cli:** pull and publish only the part of the repo its member can read ([c48d68f](https://github.com/holistics/anfra/commit/c48d68fb4df0ef2af64d5e9be6af8c094f23c7a2))

### Miscellaneous Chores

* restrict data apps to using declared datasets only ([89c8e78](https://github.com/holistics/anfra/commit/89c8e785eb47f6fc1fd8778c8939a412425e94c0))
## [0.26.0](https://github.com/holistics/anfra/compare/v0.25.1...v0.26.0) (2026-12-15)

### Features

* **sdk:** deprecate FilterDeclaration.options in favor of suggestedOptions ([c7ca13c](https://github.com/holistics/anfra/commit/c7ca13cd0422aae09398ddcca19798269462d522))
* **skills:** how to build apps for readers who don't have permission to query datasets ([52bd675](https://github.com/holistics/anfra/commit/52bd67551233c6fcbf2b4e1b0a6112e2e62c04cd))

### Bug Fixes

* **skills:** give the data app example a white page ([f6cf9ce](https://github.com/holistics/anfra/commit/f6cf9cea453a1854fa9bc676070f559800d7e145))
## [0.25.1](https://github.com/holistics/anfra/compare/v0.25.0...v0.25.1) (2026-12-09)
## [0.25.0](https://github.com/holistics/anfra/compare/v0.24.0...v0.25.0) (2026-12-02)

### ⚠ BREAKING CHANGES

* core.lineage's target.child is optional, in the input
and in each result's target. A client that reads results[].target.child
must handle it being absent.

### Features

* allow only parent in lineage besides { parent, child } ([b359be1](https://github.com/holistics/anfra/commit/b359be198528d2223e85bc4c6749fd19dbcdfa2a))
* support env variables in data_sources.yml ([3af47e0](https://github.com/holistics/anfra/commit/3af47e00143500a3564879321951dd4f5b2fcf19))
## [0.24.0](https://github.com/holistics/anfra/compare/v0.23.1...v0.24.0) (2026-11-20)

### Features

* **skills:** document that an empty group gives null, not 0 ([9002a02](https://github.com/holistics/anfra/commit/9002a0248a8a60d65739dff32b63cf8389e2d91d))
* **skills:** document how + - * / handle a null operand ([7804584](https://github.com/holistics/anfra/commit/780458484ae570e27b372be4abbbdd8a0aac3df9))
* **skills:** say a repo may turn a data app plugin off ([b5234de](https://github.com/holistics/anfra/commit/b5234de94cd075ed02a3aadcd0a88259dc8ba2e6))
* **skills:** teach query.inspect() and control.inspect(), and the menu's inspect ([0e10c6c](https://github.com/holistics/anfra/commit/0e10c6c0f5078ded870b3935681242c18938a337))

### Bug Fixes

* **skills:** the menu offers Inspect on a chart's point, not on a block ([3fd413a](https://github.com/holistics/anfra/commit/3fd413a1dfd44f2b880f31fd5d575031a4eab705))
## [0.23.1](https://github.com/holistics/anfra/compare/v0.23.0...v0.23.1) (2026-11-19)

### Features

* **skills:** looker converter ([547f001](https://github.com/holistics/anfra/commit/547f0013587bff58c015593b022c044ec7eca3ab))
* **skills:** add comments to link lookml to aml ([67cf937](https://github.com/holistics/anfra/commit/67cf9378f779ce73340a8612795cfa5d7ccb55e6))
* **skills:** reword from lookml to looker ([37cf71e](https://github.com/holistics/anfra/commit/37cf71ed1095d4f48229ee894e8801cc52463536))
* **skills:** revert change ([3fcda4a](https://github.com/holistics/anfra/commit/3fcda4a38f3fb1421fcf1ce67a44e3303b443086))
* **skills:** fix some build script ([6c00ef2](https://github.com/holistics/anfra/commit/6c00ef2a2bf323a10993cf26c27f65ba33637fbe))

### Bug Fixes

* **skills:** skipp aggregate awareness ([f0a316b](https://github.com/holistics/anfra/commit/f0a316bbe696d78d02339fc9b51c9c6cf6330c09))
* **skills:** skip persistence since anfra does not support yet ([fcbb655](https://github.com/holistics/anfra/commit/fcbb655aac6880b806c3f5e8b9fc027a24ee41a0))
## [0.23.0](https://github.com/holistics/anfra/compare/v0.22.0...v0.23.0) (2026-11-19)

### Features

* **skills:** say a measure column's models and AQL, and a bare field's row key ([68fb305](https://github.com/holistics/anfra/commit/68fb305a504ff5238f94682351177e0ac69a62cc))
## [0.22.0](https://github.com/holistics/anfra/compare/v0.21.0...v0.22.0) (2026-11-18)

### Features

* **cli:** publish repo config to cloud ([1a5aad9](https://github.com/holistics/anfra/commit/1a5aad9f7846436da7801825a2f0bb9fed818d16))
* **skills:** teach build-data-app to draw a query's annotations ([7f3fca3](https://github.com/holistics/anfra/commit/7f3fca3bb46edb151a6601e68e4c02c7302b6ce1))
* **skills:** draw annotations on horizontal bars, pies and tables ([5aea925](https://github.com/holistics/anfra/commit/5aea92531ccff3290cead0226478248cda309299))

### Bug Fixes

* **skills:** say the sdk, not the host, shows the annotations badge ([ce19ade](https://github.com/holistics/anfra/commit/ce19adead4752de47a9441f6c93997ec87181dcb))
* **skills:** say query.update clears a query's annotations at once ([0d034fe](https://github.com/holistics/anfra/commit/0d034fe74870d41c7b5aa5b83ad8e60864175493))
* **skills:** draw a focus by dimming the other rows, on line charts too ([f1ee446](https://github.com/holistics/anfra/commit/f1ee44611c768d66a2a10bb14b67d736ecf2a9da))
## [0.21.0](https://github.com/holistics/anfra/compare/v0.20.0...v0.21.0) (2026-11-17)

### Features

* let data apps configure query cache duration ([96d21b7](https://github.com/holistics/anfra/commit/96d21b77b013fe1386a96ce7718524d111b6f2bc))
* **cli:** add `anfra logs` ([8f0ec08](https://github.com/holistics/anfra/commit/8f0ec0804f27a68f79fbbac635cb317bb66714a1))
* **sdk:** support pivot pagination ([1bbf8b4](https://github.com/holistics/anfra/commit/1bbf8b414ff8a01fd0c3e0a8fa9aecd65b40d7b8))
* **sdk:** support configuring query weekStartDay ([88e6dea](https://github.com/holistics/anfra/commit/88e6deabae1dc1ee4841f232df2961a8d0296775))
* **skills:** teach app.refresh's bustCache and the host's Refresh ([a770b7b](https://github.com/holistics/anfra/commit/a770b7b41ae75dff5c56e563f6ea3ffec585f4ef))
* **skills:** teach query.execute ([7d73481](https://github.com/holistics/anfra/commit/7d73481fec7d106956b96e5ed00cedaf8bb7098f))
* **skills:** teach editing and removing a data app's entities at runtime ([1909535](https://github.com/holistics/anfra/commit/19095353b88375a793ef6f50df02c86c46526600))
* **skills:** design a Data App by default in build-data-app ([c5c7e6b](https://github.com/holistics/anfra/commit/c5c7e6b8ae1f93d3f6eec4274dc1a0709a34bcf9)), closes [holistics/anfra-skills#12](https://github.com/holistics/anfra-skills/issues/12)

### Bug Fixes

* **skills:** teach app.refresh with no bustCache ([8a0c902](https://github.com/holistics/anfra/commit/8a0c902e346f16cc9497a4bf5566895dbf692b69))
* **skills:** say what app.hasChanges counts and what query.update drops ([f119b4a](https://github.com/holistics/anfra/commit/f119b4ab9c89bce4fe61279a53966248f57ef1f4))
* **skills:** keep the data app API reference to the shape of runtime edits ([04cd059](https://github.com/holistics/anfra/commit/04cd059d9de493bb84e9f7cb24d1b4da80dd9454))
* **skills:** clear the example's charts when a query returns no rows ([02c107c](https://github.com/holistics/anfra/commit/02c107cbfcf78352ce159dd72a59e5fba84c8fae))
* **skills:** drop the web app's DESIGN.md and fix the example's bugs ([1480714](https://github.com/holistics/anfra/commit/14807146a6370469ab25c2a02974ff60a5b7c787))
* **skills:** drop the definitions footer from build-data-app ([47265b0](https://github.com/holistics/anfra/commit/47265b061201c2fb7373e4f9333dedfdd1c6711f))
* **skills:** stop asking for a definitions block on the page ([91a5333](https://github.com/holistics/anfra/commit/91a533314d999441c2becd33dc1f00ceae5b0a8f))
## [0.20.0](https://github.com/holistics/anfra/compare/v0.19.0...v0.20.0) (2026-11-11)

### Features

* docs and skills for new publish flows ([08f4c5b](https://github.com/holistics/anfra/commit/08f4c5b5b8645de01877749258bd04cfd5811042))
* **cli:** offer an e-commerce sample project in anfra init ([59b7a61](https://github.com/holistics/anfra/commit/59b7a61e5a1d9b3e08c8b61e9cffa5361d742b80))
* **cli:** tolerate sub pages for org url ([9ebd872](https://github.com/holistics/anfra/commit/9ebd872d9dd7e9f3b760e8a3136f42a19cb76b23))
* **cli:** warnings for when anfra publish might not be in step with git ([761c676](https://github.com/holistics/anfra/commit/761c67633a44607abf9fbfc39f0ac25f99882f79))
## [0.19.0](https://github.com/holistics/anfra/compare/v0.18.0...v0.19.0) (2026-11-09)

### Features

* **cli:** check for updates hourly, not twice a day ([b376f22](https://github.com/holistics/anfra/commit/b376f22fc99bcdd3c81c46aa7045bd8d2ca25185))
* **skills:** handle a Data App's errors by scope, and read them in anfra.log ([58c2c0d](https://github.com/holistics/anfra/commit/58c2c0d2331bef64ff52cf15f700c77c709b4e47))
* **skills:** add skill and links to docs ([d1ab32a](https://github.com/holistics/anfra/commit/d1ab32a326229a62ce379443c6c8a8dfd07594d7))
* **skills:** update new AML features - new relationship types, ai_context prop ([451fe69](https://github.com/holistics/anfra/commit/451fe69460b2093d77ff2d7a2e58ad74c29ac401))

### Bug Fixes

* **skills:** read a Data App's log from its last mount, and its stack lines ([d70e50a](https://github.com/holistics/anfra/commit/d70e50ae87c6517275ea543d94f829edf0b5a7f8))
* **skills:** name the SDK's stack frames anfra-sdk.js ([9204594](https://github.com/holistics/anfra/commit/9204594e2865b2e37ea5d8814d3e2ac980fbcb35))
* **skills:** read a Data App's log lines by event ([3a538d8](https://github.com/holistics/anfra/commit/3a538d8d07925396bb060739e88105a23910bf0b))
* **skills:** read a Data App's errors by their new kinds ([24ede33](https://github.com/holistics/anfra/commit/24ede3302a6f2d474dc662278a670d3441568e3c))
* **skills:** read request_id, and an empty log, in a Data App's log ([66f98c1](https://github.com/holistics/anfra/commit/66f98c18e0e588e7851dfd144b2b895a4f5e2482))
* **skills:** read a Data App's log first when the user reports a problem ([e802f3c](https://github.com/holistics/anfra/commit/e802f3c664a546b5ca0a6293b674d11856a2b1ec))
* **skills:** name validation_failed for what a control or cross-filter adds wrong ([4e9d01c](https://github.com/holistics/anfra/commit/4e9d01c86b199f938ed5622a5b4f3e8b1b224299))
## [0.17.0](https://github.com/holistics/anfra/compare/v0.16.0...v0.17.0) (2026-11-04)

### Features

* **skills:** minor updates ([2b096ca](https://github.com/holistics/anfra/commit/2b096cab76c952b8a778ffbae9c3d88d17ac0173))
* **skills:** name a relationship in with_relationships ([64c884f](https://github.com/holistics/anfra/commit/64c884f570dda064ff927b4270a7378795683505))
* **skills:** name the point's measure in query.menu ([4100913](https://github.com/holistics/anfra/commit/41009133a928917fd129f19c7c52e8eee2058e16))
* **skills:** read a filter's value, guard late libraries, find server errors ([0cc1220](https://github.com/holistics/anfra/commit/0cc1220fb1b95b6462a51ec99f3f434c0627bc18))
* **skills:** say what requestId and a throwing subscribe() listener do ([03af9b2](https://github.com/holistics/anfra/commit/03af9b2322d5dc2480b4dfa9e32988408554c3c0))
* **skills:** teach a Data App's errors by code and scope ([92a98b9](https://github.com/holistics/anfra/commit/92a98b99268d8d31f54d486e3b71a56fdb9f5f9c))

### Bug Fixes

* **skills:** clarify wording in the feedback corrections ([9caa1c8](https://github.com/holistics/anfra/commit/9caa1c87c3d0cb64555e4f6d19efc737a09ff58e))
* **skills:** find anfra serve's log with anfra status ([6f5b4ca](https://github.com/holistics/anfra/commit/6f5b4caa548c8ba622853bcd398d69a139cdfb02))
* **skills:** fix knowledge and examples for filters on aliases ([c34cfcf](https://github.com/holistics/anfra/commit/c34cfcfa4edb19344328ad00576b3529bb074783))
* **skills:** say an inactive relationship is off, not optional ([ef4e55f](https://github.com/holistics/anfra/commit/ef4e55f5edb0e2c0848382d887eef50de8b847dd))
## [0.15.0](https://github.com/holistics/anfra/compare/v0.14.2...v0.15.0) (2026-10-30)

### ⚠ BREAKING CHANGES

* **skills:** prefix skill names with anfra- to prevent collision with global agent skills

### Features

* **skills:** prefer writing AQL by self ([9334ad8](https://github.com/holistics/anfra/commit/9334ad8a05e7176953eff1a3a9ffade03a881dd2))
* **skills:** prefix skill names with anfra- to prevent collision with global agent skills ([bc70675](https://github.com/holistics/anfra/commit/bc706756ea13952e5513713792efe8eace5b5c81))
* **skills:** stamp versions in skills ([c489a9b](https://github.com/holistics/anfra/commit/c489a9bfd3866f785f47d58f8c009be871290828))
* **skills:** update installation README ([bd5a582](https://github.com/holistics/anfra/commit/bd5a58298bfe0d68e664d38a6acb245f931bf45e))
* **skills:** use new agent check commands ([53f07d2](https://github.com/holistics/anfra/commit/53f07d264f6186246b4161109d3ab39502dd0adb))

### Build

* move skills build to anfra repo ([225363f](https://github.com/holistics/anfra/commit/225363f6af7f3e49ce6f8fff5c497bb9d5ab1cef))
## [0.4.5](https://github.com/holistics/anfra-skills/compare/anfra-v0.4.4...anfra-v0.4.5) (2026-10-28)

### Features

* **plugins.anfra:** follow the host's light or dark mode with Anfra.theme ([e428bc3](https://github.com/holistics/anfra-skills/commit/e428bc34a43cf67ae8e5c09c0dcfbb2db0a2a431))
* **plugins.anfra:** open the host's menu on a chart's point with query.menu ([60fc394](https://github.com/holistics/anfra-skills/commit/60fc394fb058b1acfa2f8a96630959946bade2f2))

### Bug Fixes

* **plugins.anfra:** drop the Inspect panel's tabs from build-data-app ([b07d41f](https://github.com/holistics/anfra-skills/commit/b07d41f6cc085d7d86e24b1c17631d006ad756f4))

## [0.4.4](https://github.com/holistics/anfra-skills/compare/anfra-v0.4.3...anfra-v0.4.4) (2026-10-28)

### Bug Fixes

* **plugins.anfra:** say anfra query answers one 10,000-row page ([8b6a806](https://github.com/holistics/anfra-skills/commit/8b6a8064f416c21c79a95bef9a9430e15936aff4))
* **plugins.anfra:** say Data App queries are uncapped and what a paged result holds ([05f4c72](https://github.com/holistics/anfra-skills/commit/05f4c72d66089dcb3a5430afd1adad86947e62b2))

## [0.4.3](https://github.com/holistics/anfra-skills/compare/anfra-v0.4.2...anfra-v0.4.3) (2026-10-21)

### Features

* **plugins.anfra:** load Data App libraries from jsDelivr and cdnjs only, ES modules by +esm ([45c9ac3](https://github.com/holistics/anfra-skills/commit/45c9ac3156e3639b2f7998851cea11764b27b914))
* **plugins.anfra:** teach Data Apps' content policy and SRI hashes ([061aaf0](https://github.com/holistics/anfra-skills/commit/061aaf0126d05f418655e47db07b61e2edc6132e))

## [0.4.2](https://github.com/holistics/anfra-skills/compare/anfra-v0.4.1...anfra-v0.4.2) (2026-10-21)

### Bug Fixes

* **plugins.anfra:** require Data Apps to be one self-contained HTML file ([133e496](https://github.com/holistics/anfra-skills/commit/133e49667ce435092d6370efe25f671da80229e3))

## [0.4.0](https://github.com/holistics/anfra-skills/compare/anfra-v0.3.2...anfra-v0.4.0) (2026-10-19)

### Features

* describe the plugin system and give each built-in plugin its own reference ([f1c8cc8](https://github.com/holistics/anfra-skills/commit/f1c8cc8b0537704be523a9aa24df56016ade98a7))
* teach Anfra.plugins in place of Anfra.features ([20aa602](https://github.com/holistics/anfra-skills/commit/20aa602cbef12bd6a5ecb44b9df7d399945e0f79))

## [0.3.1](https://github.com/holistics/anfra-skills/compare/anfra-v0.3.0...anfra-v0.3.1) (2026-10-13)

### Features

* **plugins.anfra:** export a query's result in build-data-app ([891050d](https://github.com/holistics/anfra-skills/commit/891050d3b7201a67ccd25103c0832db956a2793b))

### Bug Fixes

* **plugins.anfra:** add export buttons only when the design agrees ([4388238](https://github.com/holistics/anfra-skills/commit/43882387c9ada4cb6d0e41704b2ab654f8af8609))
* **plugins.anfra:** keep export feedback out of the layout ([bb4db43](https://github.com/holistics/anfra-skills/commit/bb4db434c3c8bec49591ae35fd85966b5680c436))

## [0.3.0](https://github.com/holistics/anfra-skills/compare/anfra-v0.2.1...anfra-v0.3.0) (2026-10-12)

### ⚠ BREAKING CHANGES

* **plugins.anfra:** new semantic types and data handling

### Features

* **plugins.anfra:** new semantic types and data handling ([32c1d03](https://github.com/holistics/anfra-skills/commit/32c1d03f560129bc5f3274d609a432ed36af7103))

## [0.2.1](https://github.com/holistics/anfra-skills/compare/anfra-v0.2.0...anfra-v0.2.1) (2026-10-12)

## 0.2.0 (2026-10-08)

### ⚠ BREAKING CHANGES

* rename plugin to anfra

### Miscellaneous Chores

* rename plugin to anfra ([187ed7e](https://github.com/holistics/anfra-skills/commit/187ed7e041d84d720bd52fc5e9091c6f31c536ce))

## [0.1.1](https://github.com/holistics/anfra-skills/compare/anfra-development-v0.1.0...anfra-development-v0.1.1) (2026-10-07)

### Features

* **plugins.anfra-development:** adapt to new cli serve args ([8fe1cad](https://github.com/holistics/anfra-skills/commit/8fe1cad6a202ea680641bb18b6007c54eea565ed))

## [0.1.0](https://github.com/holistics/anfra-skills/compare/anfra-development-v0.0.3...anfra-development-v0.1.0) (2026-10-07)

### Features

* **plugins.anfra-development:** codex plugin format ([2c75e18](https://github.com/holistics/anfra-skills/commit/2c75e18485bff3547c6e53527813df0a16430af9))
* **plugins.anfra-development:** setup-repo and build-data-app skills ([610b248](https://github.com/holistics/anfra-skills/commit/610b24893c6725013615fdd47eab2289a327d26e))
* **plugins.anfra-development:** sql queries for studying data sources in aml ([6677a50](https://github.com/holistics/anfra-skills/commit/6677a506fccd6f1357209f3d4b73f639321cb243))
* **plugins.anfra-development:** update new CLI commands ([45caba2](https://github.com/holistics/anfra-skills/commit/45caba2ab64f6fd38cc4a3f1518b48daa3ed8c3b))

## 0.0.3 (2026-07-06)

### Features

* **plugins.anfra-development:** knowledge for aql having ([c615d13](https://github.com/holistics/anfra-skills/commit/c615d132f12edb573515f71a9b5ec8754d288e7c))

## 0.0.2 (2026-07-06)

### Features

* **plugins.anfra-development:** add aml validation hook ([0926734](https://github.com/holistics/anfra-skills/commit/09267347b6b563f2e27cfce586bcfca70f749b43))
* **plugins.anfra-development:** aql-writer agent ([43437c5](https://github.com/holistics/anfra-skills/commit/43437c5bd4dee2245d736caf1ba86e458d3bdb21))
* **plugins.anfra-development:** inject aqlearn and example index into aql-writer ([7abdb2b](https://github.com/holistics/anfra-skills/commit/7abdb2b78a163d2cf7a045b5045a7363ac1679fd))

### Bug Fixes

* **plugins.anfra-development:** prevent AI failing many times before reading references ([82d1396](https://github.com/holistics/anfra-skills/commit/82d139697dac0b61c0b7b2a372a6ab73e689ef17))

## 0.0.1 (2026-07-03)

### Features

* **plugins.anfra-development:** init with aml and aql skills ([434e7d8](https://github.com/holistics/anfra-skills/commit/434e7d88a2e4ef2cc7d33eaf995bfca4e4c312a9))
