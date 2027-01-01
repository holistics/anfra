## [0.33.0-rc.1](https://github.com/holistics/anfra/compare/v0.32.0-rc.1...v0.33.0-rc.1) (2027-01-01)

### Features

* **engine:** give the span of each string in an app declaration ([02870e9](https://github.com/holistics/anfra/commit/02870e941753fa66ed8344ecc328c9010d715775))
* **engine:** read a Data App's names block from its text ([0e51b63](https://github.com/holistics/anfra/commit/0e51b6327209d1d9de501c6e89ad3b036ea36886))
* **engine.validate:** check a Data App's names block ([2ecb318](https://github.com/holistics/anfra/commit/2ecb318c5aa6ea6157b7187ca2ee327d6b64842f))
* **engine.validate:** warn about an installed app's template block ([26a1a3c](https://github.com/holistics/anfra/commit/26a1a3c3db1c09f140727ff3c36576e4125f4544))
* **sdk.app:** read a page's names block with Anfra.names ([964c897](https://github.com/holistics/anfra/commit/964c897e3b16e389689077e3f92a9d1f1128eeb9))
* **shared:** read and write the template block of an installed app ([381fc0c](https://github.com/holistics/anfra/commit/381fc0c9a62a7f64adb75bba7444ac18361c5c2c))
* **shared:** name a template installed from a folder as local:<folder> ([c807ef2](https://github.com/holistics/anfra/commit/c807ef2446434f5a325c00e092dd312d86a82999))

### Bug Fixes

* **sdk.app:** let a page serialize and await the names it reads ([79ac82f](https://github.com/holistics/anfra/commit/79ac82feb5a1d14341f2fa1cb4170d0c3910e045))
* **shared:** find a mapped value escaped in both AQL and its string ([4d71694](https://github.com/holistics/anfra/commit/4d71694aee84260d8b8c8a13a6717b1078cbfdc5))
* **shared:** refuse a local path anywhere in an app's template block ([9935415](https://github.com/holistics/anfra/commit/993541517d1f83953e7c1897b203c2270f264911))
* **shared:** find an app's template block as its other data scripts are found ([5ef202f](https://github.com/holistics/anfra/commit/5ef202ff40eb4086bee364a0d0e88bc06e2d2b9a))
## [0.32.0](https://github.com/holistics/anfra/compare/v0.31.0...v0.32.0) (2026-12-30)

### Features

* **engine.sidecar:** list the names an AQL query reads ([7af1c87](https://github.com/holistics/anfra/commit/7af1c879a84e92db9c447e086799fb51896fd5bf))

### Build

* bump anfra-node to 0.27.2 ([c0b2253](https://github.com/holistics/anfra/commit/c0b225398f5deb000fa62d2a0d4b39f5a5ad0ae9))
## [0.31.0](https://github.com/holistics/anfra/compare/v0.30.0...v0.31.0) (2026-12-30)

### ⚠ BREAKING CHANGES

* disable pooling for duckdb by default to avoid holding memory
* **engine:** clean up
* check called query against data app's declared queries
* identify a app within a page by name instead of index
* remove quickjs app declaration reader

### Features

* sl commands ([c57f847](https://github.com/holistics/anfra/commit/c57f8477c7ddda3371193dc3fc719b9e6912d01a))
* more data source pool settings - enablement, max idle, max total ([f1349ce](https://github.com/holistics/anfra/commit/f1349ce731744a1854470df7ee2c42c2fd20034b))
* more ENV for pool settings ([7e7f43d](https://github.com/holistics/anfra/commit/7e7f43d648af543648da65888a25f376a6feeaaf))
* disable pooling for duckdb by default to avoid holding memory ([881490e](https://github.com/holistics/anfra/commit/881490e5484a30e2daeb3c407a4b2ff69da2297b))
* **cli:** print the warnings an org's server gives a publish ([77adc78](https://github.com/holistics/anfra/commit/77adc7854e3df69d2fca0a39c85f78cf9c9e6efc))
* **serve:** read the sidecar restart settings ([bd261a9](https://github.com/holistics/anfra/commit/bd261a9c8fc7532be8ac0ea1d3319bff3cd5eaf2))
* **serve:** restart canal-query when it exits ([d3a2bc0](https://github.com/holistics/anfra/commit/d3a2bc0a9e02ce356a693a44cb070df01501b063))
* **serve:** restart anfra-node and canal-lake when they exit ([a723f5f](https://github.com/holistics/anfra/commit/a723f5f285b6a5039bab626cc55424b3adf32a86))
* **serve:** keep and check the sidecars' binaries for restarts ([0d54af4](https://github.com/holistics/anfra/commit/0d54af4776f277e878566292a0a9b2bafad6e73f))
* **serve:** fail with sidecar_exited when a sidecar exits mid-request ([d55abbf](https://github.com/holistics/anfra/commit/d55abbfcf04f596ae09f6c05d9d38df97b854b40))
* **serve:** show the sidecars' restarts in anfra status ([7516437](https://github.com/holistics/anfra/commit/7516437340f7024cd054bb2ffe547698a98997c5))
* **serve:** add a switch that turns sidecar restarts off ([b7a28c6](https://github.com/holistics/anfra/commit/b7a28c61b506e8362f068364dc193ff599253d17))
* check called query against data app's declared queries ([3538e4c](https://github.com/holistics/anfra/commit/3538e4c7c2cfd13b4555795fbb959723d20661f8))
* **engine:** read a Data App's app declaration from its text ([e08a4e0](https://github.com/holistics/anfra/commit/e08a4e0c80ebfaeb5c5e61392bc16cc4ae8e621f))
* **engine.validate:** check a Data App's app declaration ([27456d3](https://github.com/holistics/anfra/commit/27456d314e6b43b5bc4eb22df43381415d636c6b))
* **sdk.app:** add query.setPageSize ([f7b69cb](https://github.com/holistics/anfra/commit/f7b69cb0e0cce41e80e5bd45a9aae2918ae73f47))
* **sdk.app:** load an app written as data with Anfra.loadApp ([8ac1d65](https://github.com/holistics/anfra/commit/8ac1d653a00c15b87c81704dfe91a76d6413fe55))
* **skills:** write a Data App's declaration as data by default ([cee8b64](https://github.com/holistics/anfra/commit/cee8b64fb0923f7869ca233f2c4a845c1903dc0d))

### Bug Fixes

* setting to allow plugin exploratory queries e.g. vud on declarative apps ([700487d](https://github.com/holistics/anfra/commit/700487d081d2ff9d94dccc859009eaa2805762a1))
* **serve:** unpack the sidecars where chmod is refused ([1f0d40d](https://github.com/holistics/anfra/commit/1f0d40d9703ae13ef97f3b7130782226bcdfefc5))
* **serve:** end a sidecar's health check at the deadline ([9e0ba74](https://github.com/holistics/anfra/commit/9e0ba748a9c060f80faf748f708cf0e526e7ee89))
* **serve:** end a crashed sidecar's leftover processes on Windows ([97e3e2c](https://github.com/holistics/anfra/commit/97e3e2cb8f868eed3d39d02863a2eadf478c4086))
* send postgres client certificates, via anfra-canal 1.3.1 ([49cc1d4](https://github.com/holistics/anfra/commit/49cc1d482c919e238d02238d57ee05f3c7b69b9f))
* **engine:** limit an app declaration's names to 100 characters ([90a70a2](https://github.com/holistics/anfra/commit/90a70a28653acaee2b628693a769c4e485c76351))
* **engine:** read an app declaration only where the page's document has it ([8e4c031](https://github.com/holistics/anfra/commit/8e4c0315341343a82d58ea75d222be92db9804bb))
* **engine.validate:** report an app declaration below the script that loads it ([eaaff8b](https://github.com/holistics/anfra/commit/eaaff8b24bbfff490b3c802a3866bd881ea65ade))
* **sdk.app:** leave the converted text's position out of a JSON error ([0862a22](https://github.com/holistics/anfra/commit/0862a2283ddd091d1eb9a0ab15fd0fc57916ed7f))
* **skills:** say how long a name in an app declaration can be ([11607e6](https://github.com/holistics/anfra/commit/11607e6208f200dc16484c43e9e33001f202dd6b))

### Build

* bump anfra-node to 0.27.0 ([c1820d9](https://github.com/holistics/anfra/commit/c1820d9aae5168f6601819169a0b7eb26d3055ea))
* bump anfra-node to 0.26.0 and anfra-canal to 1.4.0 ([649cbe8](https://github.com/holistics/anfra/commit/649cbe81d89e2f2dea80e83c580b6bb1ccb529bf))

### Miscellaneous Chores

* remove quickjs app declaration reader ([070a8a0](https://github.com/holistics/anfra/commit/070a8a047ed13a1e5bd2fd801ada3c861b030186))
* identify a app within a page by name instead of index ([4a68158](https://github.com/holistics/anfra/commit/4a6815899b5b655f6e92257151c9b4746e84caf1))
* **engine:** clean up ([e4a4030](https://github.com/holistics/anfra/commit/e4a403069379c0a308753629b15dfaea11a7c134))

### Security

* bump es-toolkit to 1.53.1 (W53) ([3f081bd](https://github.com/holistics/anfra/commit/3f081bdc50c6e545972f00178515fc8dd0ab3dac))
* bump jsdom to 27.0.1 so parse5 moves to 8.1.1 (W53) ([19046c6](https://github.com/holistics/anfra/commit/19046c67dbe97e54cd8e22b64a29716f54545cdf))
* bump Go to 1.27.5 and golang.org/x/net to 0.64.0 ([1725ee1](https://github.com/holistics/anfra/commit/1725ee1b834a34c5ca84adb1ee55a151162179eb)), closes [#209](https://github.com/holistics/anfra/issues/209)
* bump ws, minimatch, glob, vite, air (W52) ([2b4cf58](https://github.com/holistics/anfra/commit/2b4cf58d240d1d7700e0d9fc5641183ed439d257))
## [0.30.0](https://github.com/holistics/anfra/compare/v0.29.0...v0.30.0) (2026-12-24)

### Features

* allow configuring data source pool durations ([251a7b2](https://github.com/holistics/anfra/commit/251a7b253a293960346da588fdcf1a2260d4b44e))

### Bug Fixes

* inform about folders losing their shares after removal ([9cb6bd5](https://github.com/holistics/anfra/commit/9cb6bd5ed4f2d656e554e44e7394d138cd468305))
## [0.29.0](https://github.com/holistics/anfra/compare/v0.28.0...v0.29.0) (2026-12-23)

### Features

* show banner for missing datasets list in data app ([d74b765](https://github.com/holistics/anfra/commit/d74b765506e3858e4dee2aa464feb9209bcf5799))
* show badge on inspect button when there are problems ([bc0966c](https://github.com/holistics/anfra/commit/bc0966caa64486ac00a6c54fcfa0fd7dfad63524))
* record each command's trace to the user's own endpoint ([94c476c](https://github.com/holistics/anfra/commit/94c476c335691a1d02394d9fc68827ce61741517))
* trace a coding agent's session and its tasks ([565ceb0](https://github.com/holistics/anfra/commit/565ceb080153cb8aad1f27a0e0f709282b94e392))
* show shares_removed warning ([96aeb1f](https://github.com/holistics/anfra/commit/96aeb1fbe32386a06e0b50148aabbd696ce7d277))
* init with shared folder to make it seamless when publishing to anfra cloud ([5dfa3aa](https://github.com/holistics/anfra/commit/5dfa3aae9a8c384d39c79d4dab18fcd8dc1aab8e))
* **engine.sidecar:** let anfra-node decide its worker count ([efdefea](https://github.com/holistics/anfra/commit/efdefea2364438f5139cb12ae5b06f86bfc67583))
* **shared:** take an experimental section in the repo's settings files ([4d57766](https://github.com/holistics/anfra/commit/4d57766ef72a597b9af875d0607eb15ce7381b63))
* **shared:** record traces with declared keys and data settings ([82eeb3a](https://github.com/holistics/anfra/commit/82eeb3a683c933cebbbc20c84cc694ca4bf05243))
* **skills:** add a skill to set up observability ([8a5d8fc](https://github.com/holistics/anfra/commit/8a5d8fcadeffb6b538a8539fda9f4946e3dd6b16))

### Security

* refuse core.search under --restrict-to ([082d62f](https://github.com/holistics/anfra/commit/082d62f1cbcdee6c218f5429b82258e687315917))
## [0.28.0](https://github.com/holistics/anfra/compare/v0.27.0...v0.28.0) (2026-12-22)

### ⚠ BREAKING CHANGES

* **engine:** status's sidecars.node and sidecars.canal-query are
objects, not strings. Read sidecars.node.health and
sidecars.canal-query.health for "ok" or the error. anfra-node's pool
is in sidecars.node.pool, not node_pool.

### Features

* install anfra on windows with install.ps1 ([8f31f70](https://github.com/holistics/anfra/commit/8f31f706ae78508bd8c616489ba7e6e88beebcbf))
* **cli:** build anfra for windows ([2e57963](https://github.com/holistics/anfra/commit/2e57963657bcd9f64366cf817fe21f2f970d9589))
* **cli:** write .gitattributes in anfra init ([d84742a](https://github.com/holistics/anfra/commit/d84742ac1fa364f6be206d6359b7cb30cf5fc6bc))
* **cli:** verify a release's checksum before anfra updates ([714ce3f](https://github.com/holistics/anfra/commit/714ce3fd509e6ece00f3218412c3f8aaf9aee538))
* **cli:** update anfra on windows from its .zip ([82ca242](https://github.com/holistics/anfra/commit/82ca2420df48e29514a9eb38688f460cfa3cbe27))
* **engine:** report anfra-node's worker pool in status ([b0490c9](https://github.com/holistics/anfra/commit/b0490c920e4b291c7337a805e8445bd7f8ca7f7f))
* **engine:** report anfra-node's pool under its sidecar in status ([545a7d4](https://github.com/holistics/anfra/commit/545a7d4da6e1f828177679fceb2f64b36faa3307))
* **engine.sidecar:** run one worker in the anfra-node anfra spawns ([085376f](https://github.com/holistics/anfra/commit/085376f1db39988dc930f353ea40fc1ac82443c7))
* **engine.sidecar:** stop sidecars on windows ([e5a0584](https://github.com/holistics/anfra/commit/e5a05847c3c6df5db6f92e90f02ffc7e036e7f44))
* **engine.sidecar:** stop sidecars on windows without a console ([bc4d78d](https://github.com/holistics/anfra/commit/bc4d78db323c87394f2b1382b95fccf20090b973))
* **engine.sidecar:** end sidecars with anfra on windows ([1cdf4a1](https://github.com/holistics/anfra/commit/1cdf4a1c8d9dc2066d6630b27c783855fd5aad30))
* **engine.sidecar:** unpack sidecars on windows a folder per version ([6ab108c](https://github.com/holistics/anfra/commit/6ab108c3feb759f749c8d90649e11e97959c6264))
* **engine.sidecar:** ship duckdb.dll with canal on windows ([93ecee7](https://github.com/holistics/anfra/commit/93ecee7f5e124c24c67a252f59bf3e08c2beb1a4))
* **engine.sidecar:** stop anfra-node with ctrl-break on windows ([e03fcda](https://github.com/holistics/anfra/commit/e03fcda0e78e02cfe501e9dd895739cf350ac102))
* **skills:** say how to install and query anfra on windows ([8b3ee2a](https://github.com/holistics/anfra/commit/8b3ee2af9235d3e251b62866b6cd200156cef38c))

### Bug Fixes

* keep saving files on windows while others read them ([5f79ebc](https://github.com/holistics/anfra/commit/5f79ebc994e7cd2d95f4db6e75c27ea80ad8fcb4))
* save logins on windows, private to the user ([fab2706](https://github.com/holistics/anfra/commit/fab2706818a91fed879d9ce8227f88c70f970f53))
* give exports standard file links on windows ([22303e4](https://github.com/holistics/anfra/commit/22303e4aa1358362efb69eff966c143e11573a9b))
* refuse paths windows reads another way ([9f314e7](https://github.com/holistics/anfra/commit/9f314e784c22f3b1ef42304bdb3fdff303a72182))
* leave %localappdata%\anfra alone on windows ([f71526e](https://github.com/holistics/anfra/commit/f71526e68b851725ea109c5eae3b2c1e0d1cf19a))
* give data apps windows' time zone ([750a50c](https://github.com/holistics/anfra/commit/750a50c5df642ce769b4a1cde0ef216ead2b0d10))
* recognise duckdb's lock message on windows ([de80931](https://github.com/holistics/anfra/commit/de809316cae07855bd016219bc0a312c15ad1d5e))
* keep private files private on windows ([ee89e3a](https://github.com/holistics/anfra/commit/ee89e3a25dab41abe56209cdd8f3b815e6b8d52b))
* keep exports and upload copies private on windows ([a514c1f](https://github.com/holistics/anfra/commit/a514c1f8407321b401e34fbff17c292f458f55e9))
* publish text files with lf line endings ([a5ad395](https://github.com/holistics/anfra/commit/a5ad395463a062f9a4c3bb14c7ae3e205644fb26))
* don't take the home folder for an anfra repo ([899a815](https://github.com/holistics/anfra/commit/899a815fb3b38ae6f7f78d2a876196df8a4122dd))
* check windows access lists as windows writes them ([ebaa0b9](https://github.com/holistics/anfra/commit/ebaa0b9b58e864a3b43432bd71124347bb118564))
* treat files the org stores with crlf as the folder's own ([686eaf9](https://github.com/holistics/anfra/commit/686eaf98be381f1583b7df0a1af28682435e1cf9))
* don't send ctrl-break to a sidecar that already exited ([3a838b5](https://github.com/holistics/anfra/commit/3a838b543f3db3ad152ee635e90a7af5e6a70c95))
* refuse conin$ and conout$ as file names on windows ([907a3a4](https://github.com/holistics/anfra/commit/907a3a45574794904b442b6b81ac651db105bdca))
* keep binary files without a zero byte as they are in publish ([1c019bd](https://github.com/holistics/anfra/commit/1c019bd545562f03f5ced7064ef397dd55c9040a))
* **appserve:** reload only the data apps that changed on windows ([3ac4e74](https://github.com/holistics/anfra/commit/3ac4e748ca7c45ba3eaf2aaefcab31e7a4644bba))
* **appserve:** refuse a dot-file asked for by its short name on windows ([ba69eee](https://github.com/holistics/anfra/commit/ba69eee7eb82ccb1f0d553c1a7713ae75531d0b6))
* **cli:** move serve aside from a taken port on windows ([8bb66f0](https://github.com/holistics/anfra/commit/8bb66f0afba92ef337b34fe32dfc227d38119ce7))
* **cli:** stop the console's server on windows ([ceaee5d](https://github.com/holistics/anfra/commit/ceaee5d57e9ce969b85ff4030f71145a01adc3ac))
* **cli:** show colors in older windows console windows ([affbf1b](https://github.com/holistics/anfra/commit/affbf1bd2d99f39182b771e539dbbd671325cbfc))
* **cli:** let windows users type answers to questions ([91f3843](https://github.com/holistics/anfra/commit/91f384377d9cfa9127d3856ec6e414997a86e2d1))
* **cli:** restart the console on windows after update ([7159681](https://github.com/holistics/anfra/commit/7159681696cfacb088f467037540454ce617d065))
* **cli:** say github is unreachable when a release's checksums can't be fetched ([9d6dbcf](https://github.com/holistics/anfra/commit/9d6dbcf184c1409fd1c9e2574accd33ac21cdac7))
* **cli:** refuse a login file others can change on windows ([97e75fe](https://github.com/holistics/anfra/commit/97e75feacab0bf6779602507afb37e86426e910d))
* **cli:** clean up old binaries in a folder whose path holds [ ([5a90225](https://github.com/holistics/anfra/commit/5a90225bbd3f42692a98fde06091bfbe33a62664))
* **engine.sidecar:** send each request's deadline to anfra-node ([164e894](https://github.com/holistics/anfra/commit/164e89413dfe2baa69470994f48474b0e8273406))
* **engine.sidecar:** keep a far deadline's timeout header positive ([22d06cc](https://github.com/holistics/anfra/commit/22d06cc8a809dd21dabe049119e6b30bebab588a))
* **engine.sidecar:** keep the socket's folder private on windows ([84a75fa](https://github.com/holistics/anfra/commit/84a75fabc1857c4df0c2e6b789ac6f9cdcd2d48e))
* **engine.sidecar:** retry unpacking a sidecar an antivirus holds ([1eb4635](https://github.com/holistics/anfra/commit/1eb46357f46fcff719581d0e922818906469f2cf))
* **skills:** read windows paths in the hooks as windows writes them ([7dc8d04](https://github.com/holistics/anfra/commit/7dc8d04fb4032b4f71c35da74e6c292915133540))
* **skills:** read json-escaped paths in the hooks on windows only ([2efa938](https://github.com/holistics/anfra/commit/2efa938ba5d4f4fc41725199934c87563c7cef44))

### Build

* add anfra's icon for the windows binaries ([aeda62a](https://github.com/holistics/anfra/commit/aeda62a7452d731acadfaf7edd26f6b6b4989e25)), closes [#8A51D4](https://github.com/holistics/anfra/issues/8A51D4)
* remove the unused windows icon ([1414597](https://github.com/holistics/anfra/commit/1414597b7bde726e7453616b087d1acc438f054f))
* anfra-canal v1.3.0 ([a28f807](https://github.com/holistics/anfra/commit/a28f8078f5e00af73d48e5e8114090ea04348306))
* drop the windows-only third-party notice ([32b83bd](https://github.com/holistics/anfra/commit/32b83bd21d4b150bee6e04d6b43d0babb0f0c24b))
## [0.27.0](https://github.com/holistics/anfra/compare/v0.26.0...v0.27.0) (2026-12-21)

### ⚠ BREAKING CHANGES

* restrict data apps to using declared datasets only

### Features

* **appserve:** make sidebar apps links, so Ctrl/Cmd-click opens a new tab ([1ca4c6c](https://github.com/holistics/anfra/commit/1ca4c6cfac5370107342111839ff8c915d1a4c8b))
* **cli:** pull and publish only the part of the repo its member can read ([c48d68f](https://github.com/holistics/anfra/commit/c48d68fb4df0ef2af64d5e9be6af8c094f23c7a2))

### Bug Fixes

* **appserve:** let Close end an event stream that is just opening ([f67052b](https://github.com/holistics/anfra/commit/f67052bf34c116127bdac8d6c36672a438596a98))

### Build

* anfra-node 0.24.0 ([da5c95a](https://github.com/holistics/anfra/commit/da5c95a782bbcb4a4f3643d51f137ed5ff15d136))

### Miscellaneous Chores

* restrict data apps to using declared datasets only ([89c8e78](https://github.com/holistics/anfra/commit/89c8e785eb47f6fc1fd8778c8939a412425e94c0))
## [0.26.0](https://github.com/holistics/anfra/compare/v0.25.1...v0.26.0) (2026-12-15)

### ⚠ BREAKING CHANGES

* make sql in output optional
* **sdk:** build cross-filters using "or" filters instead for AQL expresssions
* **engine:** make AppDeclarationReader.Read takes the datasets

### Features

* add --only-governed-queries flag to disable ungoverned SQL queries ([64a8258](https://github.com/holistics/anfra/commit/64a8258dc7073b866eed06d336bdefdf0e56ebec))
* add mode --restrict-to=using-data-app-datasets ([ec2cee9](https://github.com/holistics/anfra/commit/ec2cee90d9b68d316478c8c856dade0e4b7716ee))
* usage doc for enabling AML Rust engine ([7b2e7ab](https://github.com/holistics/anfra/commit/7b2e7ab5c2541a99d57f6e0803422aa9c7bca83c))
* **engine:** make AppDeclarationReader.Read takes the datasets ([0cc8b8f](https://github.com/holistics/anfra/commit/0cc8b8f6971593ecd2bb1cd6c2d4fe84335ad5cf))
* **sdk:** include permissions in dataset descriptor ([ad218b6](https://github.com/holistics/anfra/commit/ad218b6b8a577215e66ccc7dc57a8b545530eb68))
* **sdk:** deprecate FilterDeclaration.options in favor of suggestedOptions ([c7ca13c](https://github.com/holistics/anfra/commit/c7ca13cd0422aae09398ddcca19798269462d522))
* **skills:** how to build apps for readers who don't have permission to query datasets ([52bd675](https://github.com/holistics/anfra/commit/52bd67551233c6fcbf2b4e1b0a6112e2e62c04cd))

### Bug Fixes

* **skills:** give the data app example a white page ([f6cf9ce](https://github.com/holistics/anfra/commit/f6cf9cea453a1854fa9bc676070f559800d7e145))

### Build

* anfra-node v0.21.0 ([eb77285](https://github.com/holistics/anfra/commit/eb77285b5e0cc6866ba1ffe2c74fd1eb69a69789))

### Miscellaneous Chores

* make sql in output optional ([5e88de0](https://github.com/holistics/anfra/commit/5e88de027d24020cf1819784f7499304da9856c1))
* **sdk:** build cross-filters using "or" filters instead for AQL expresssions ([3b656d1](https://github.com/holistics/anfra/commit/3b656d1ff8421585eb4b8994feeec3befa13baf8))
## [0.25.1](https://github.com/holistics/anfra/compare/v0.25.0...v0.25.1) (2026-12-09)

### Security

* safer default for duckdb - disallow community extensions, including shellfs ([c3f7607](https://github.com/holistics/anfra/commit/c3f7607ea83167affd49755881015a79aef64052))
## [0.25.0](https://github.com/holistics/anfra/compare/v0.24.0...v0.25.0) (2026-12-04)

### ⚠ BREAKING CHANGES

* core.lineage's target.child is optional, in the input
and in each result's target. A client that reads results[].target.child
must handle it being absent.

### Features

* **engine:** expose hook to refine/narrow the answer of an op ([2b3d1fb](https://github.com/holistics/anfra/commit/2b3d1fb6a646165441285f7e6f5799e9884534a5))
* add app.declaration, what a Data App declares ([94efbbd](https://github.com/holistics/anfra/commit/94efbbd0a686d0a7a788636d76faea235d6b3523))
* **engine:** add ReadAppDeclaration ([ad0f0c9](https://github.com/holistics/anfra/commit/ad0f0c9df93aca9eab082563a45cedce66b546d0))
* **engine:** support "index" detail for `anfra show` to get object locations ([b36d001](https://github.com/holistics/anfra/commit/b36d001c70b28abdc937a3b89799380b32f69807))
* **sdk:** build the entry that reads a Data App's declaration ([2077ab1](https://github.com/holistics/anfra/commit/2077ab151896aab4c770b68af89d1fcb678a4f52))
* **sdk:** ship the declaration bundle in dist with its protocol ([b4461f2](https://github.com/holistics/anfra/commit/b4461f2467dc72e3f8f0ea18cdab53c6c24aeeb6))
* **shared:** read a Data App's declaration in a wasm sandbox ([4dd845f](https://github.com/holistics/anfra/commit/4dd845f33420bc9b4b93e1b24febdc2358af0da5))
* allow only parent in lineage besides { parent, child } ([b359be1](https://github.com/holistics/anfra/commit/b359be198528d2223e85bc4c6749fd19dbcdfa2a))
* support env variables in data_sources.yml ([3af47e0](https://github.com/holistics/anfra/commit/3af47e00143500a3564879321951dd4f5b2fcf19))
* expose tags ([7ca7f93](https://github.com/holistics/anfra/commit/7ca7f9343c6d3ee1183becf1fede070f2ee67dd0))
* **engine.sidecar:** bump anfra-node ([b9138cb](https://github.com/holistics/anfra/commit/b9138cb36a96f1f3fb37958c33d668a47d572376))
* **engine.sidecar:** bump anfra node ([67c6014](https://github.com/holistics/anfra/commit/67c601442dfb1555b3775fa0cfaef60904686e10))
* **engine.sidecar:** bump anfra-node to v0.18.4 ([5961e79](https://github.com/holistics/anfra/commit/5961e79cfe5d9f05feda594cc690c50ddfb33ec6))

### Bug Fixes

* **sdk:** keep the SDK's version out of the embedded declaration entry ([08676d3](https://github.com/holistics/anfra/commit/08676d37789891029fcdbad8ace09c2257e1c93b))
* **sdk:** save a rendering whose Blob comes from another realm ([0256bcd](https://github.com/holistics/anfra/commit/0256bcd90f757bb5c989f9c5302610b37553ba09))
* **sdk:** save a rendering sent as a File from another realm too ([34ed73e](https://github.com/holistics/anfra/commit/34ed73e1be72e52001739eb750e58df552c4cc52))
* **shared:** report no_app only when nothing else went wrong ([7993a13](https://github.com/holistics/anfra/commit/7993a137d576300c03fe02351b66c95788e3c27f))
* **sdk.app:** wait for a run in flight with the same inputs instead of resending it ([7ec2ae1](https://github.com/holistics/anfra/commit/7ec2ae1aba907e9ec591b659560ec7c46d1b4ac2))
* **sdk.app:** resend after an abort or a cache bust, and join from listeners ([19f81bd](https://github.com/holistics/anfra/commit/19f81bd0cc2c688b6042d1cbd6f2c7ad75572d42))

### Performance Improvements

* **engine:** load the app declaration SDK entry as bytecode ([2e7f5d4](https://github.com/holistics/anfra/commit/2e7f5d477f8d5f8b51daebc0457d6b87063f31b6))
## [0.24.0](https://github.com/holistics/anfra/compare/v0.23.1...v0.24.0) (2026-11-20)

### Features

* **appserve:** install only the plugins the repo's settings leave on ([bcb8a5b](https://github.com/holistics/anfra/commit/bcb8a5beffb5cf9952b767d5f82909b4dd272227))
* **appserve:** bring the sidebar in line with Cloud's ([508131f](https://github.com/holistics/anfra/commit/508131f1a7a9a32dddb01da5b505420f906c5765))
* **design:** mark the current nav item with the neutral fill ([d106820](https://github.com/holistics/anfra/commit/d106820e107683942f89e7c01bf56749bf0d3340))
* **sdk:** reveal a query or control in the panel, from query.inspect() or a menu command ([55e4b0b](https://github.com/holistics/anfra/commit/55e4b0bee2de50eefe809cf17e75897e69f67775))
* **sdk:** inspect honors the panel's reveal, and offers Inspect in the menu ([e174f10](https://github.com/holistics/anfra/commit/e174f102078d95818a36b14795b8babd51846ef3))
* **shared:** add apps.plugins settings for the sdk plugins ([9d61867](https://github.com/holistics/anfra/commit/9d61867da43093e0fd1fa4af8fe1816d2a68ee82))
* **skills:** document that an empty group gives null, not 0 ([9002a02](https://github.com/holistics/anfra/commit/9002a0248a8a60d65739dff32b63cf8389e2d91d))
* **skills:** document how + - * / handle a null operand ([7804584](https://github.com/holistics/anfra/commit/780458484ae570e27b372be4abbbdd8a0aac3df9))
* **skills:** say a repo may turn a data app plugin off ([b5234de](https://github.com/holistics/anfra/commit/b5234de94cd075ed02a3aadcd0a88259dc8ba2e6))
* **skills:** teach query.inspect() and control.inspect(), and the menu's inspect ([0e10c6c](https://github.com/holistics/anfra/commit/0e10c6c0f5078ded870b3935681242c18938a337))

### Bug Fixes

* **appserve:** keep the peek's theme menu inside it, steady the edges ([5ea765f](https://github.com/holistics/anfra/commit/5ea765f95b6d2cf35cedf860ea50ba1f028baac6))
* **sdk:** offer Inspect on a chart's rows only, never on a block ([6df2cda](https://github.com/holistics/anfra/commit/6df2cda8e1647cf5b90aa10c6d31897fcb44c5c0))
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

* **engine:** describe a measure's models and AQL, and a dataset's relationships ([c2b53e5](https://github.com/holistics/anfra/commit/c2b53e5913026bb79b3929bb811b70c08ad17748))
* **sdk:** carry a measure's models and AQL, and a dataset's relationships ([649cd70](https://github.com/holistics/anfra/commit/649cd7041c8b54f9a3384f922541bacd7277a620))
* **sdk:** view underlying data of a dataset metric, a ratio or a filtered measure ([3919f91](https://github.com/holistics/anfra/commit/3919f914d3965de36161b3eb4458d5eaa9479885))
* **sdk:** view underlying data of every measure by its models and AQL, with its column ([9bbdf90](https://github.com/holistics/anfra/commit/9bbdf9033f8f1cb05bd9e104115253588c4b6153))
* **skills:** say a measure column's models and AQL, and a bare field's row key ([68fb305](https://github.com/holistics/anfra/commit/68fb305a504ff5238f94682351177e0ac69a62cc))

### Bug Fixes

* **sdk:** view underlying data of a filtered aggregate written model first ([2d058ca](https://github.com/holistics/anfra/commit/2d058ca08ee30c4f557afdcfc16cb584fb6cd36c))
## [0.22.0](https://github.com/holistics/anfra/compare/v0.21.0...v0.22.0) (2026-11-18)

### Features

* **cli:** publish repo config to cloud ([1a5aad9](https://github.com/holistics/anfra/commit/1a5aad9f7846436da7801825a2f0bb9fed818d16))
* **engine.query:** pick the AQL compiler per repo with aql.compiler ([c83f951](https://github.com/holistics/anfra/commit/c83f951e28ff9457888e006ef4af802c79703034))
* **engine.validate:** pick the AQL compiler with aql.compiler.version ([4a0f6de](https://github.com/holistics/anfra/commit/4a0f6ded05575aa7185c85e35e9daffb0214a9c8))
* **sdk:** let plugins annotate a query's result with kernel.annotate ([9898a6c](https://github.com/holistics/anfra/commit/9898a6cacd381f7b3723c07f5cd1463e69d6ca9d))
* **sdk:** badge the annotations a chart doesn't draw, and list them in the rows menu ([59c18f4](https://github.com/holistics/anfra/commit/59c18f4752b96ad872193a05d1e007fe47e1925c))
* **sdk:** say where a rows menu target was opened ([11a746d](https://github.com/holistics/anfra/commit/11a746d0079699153c6c1831265db39bd70e5776))
* **skills:** teach build-data-app to draw a query's annotations ([7f3fca3](https://github.com/holistics/anfra/commit/7f3fca3bb46edb151a6601e68e4c02c7302b6ce1))
* **skills:** draw annotations on horizontal bars, pies and tables ([5aea925](https://github.com/holistics/anfra/commit/5aea92531ccff3290cead0226478248cda309299))

### Bug Fixes

* **sdk:** draw the annotations popover at its full size as it opens ([567c2d4](https://github.com/holistics/anfra/commit/567c2d4c42b92d8386b5c11bd4dc3f17989beec3))
* **sdk:** clear a query's annotations as soon as the definition updates it ([f753952](https://github.com/holistics/anfra/commit/f753952495ad536a2c7cf2cebcdce762cb116b1c))
* **sdk:** pad the annotations example's popover and open it where asked ([41a84c5](https://github.com/holistics/anfra/commit/41a84c5c1886f989be19c6a43451126a47d7fa01))
* **sdk:** read timestamp periods as dates in the annotations example ([2e5bd15](https://github.com/holistics/anfra/commit/2e5bd15dd638362dd78a3f22f456441cd90a94e0))
* **skills:** say the sdk, not the host, shows the annotations badge ([ce19ade](https://github.com/holistics/anfra/commit/ce19adead4752de47a9441f6c93997ec87181dcb))
* **skills:** say query.update clears a query's annotations at once ([0d034fe](https://github.com/holistics/anfra/commit/0d034fe74870d41c7b5aa5b83ad8e60864175493))
* **skills:** draw a focus by dimming the other rows, on line charts too ([f1ee446](https://github.com/holistics/anfra/commit/f1ee44611c768d66a2a10bb14b67d736ecf2a9da))
## [0.21.0](https://github.com/holistics/anfra/compare/v0.20.0...v0.21.0) (2026-11-17)

### Features

* query cache manager ([29eadb2](https://github.com/holistics/anfra/commit/29eadb2aef07eb874b4c0ca0364f43fb4b1461d8))
* cache clean op ([732153a](https://github.com/holistics/anfra/commit/732153a557491d6bb97dd665599554da832fded3))
* anfra cache status ([b9bab25](https://github.com/holistics/anfra/commit/b9bab258dd27584b54a9d0e2860bedd5dc7858a3))
* cache sweep routine ([b13d005](https://github.com/holistics/anfra/commit/b13d005b671474e69b8209cbbcc559df29996976))
* wire up query cache into execution ([ac7aa75](https://github.com/holistics/anfra/commit/ac7aa75ea1a5aaf51fd655cb462a5eccbf231b13))
* integrate query cache into SDK query runs ([bf4b9df](https://github.com/holistics/anfra/commit/bf4b9df2495d31b42d05503cad3f8bce0b0a7525))
* integrate query cache into Inspect plugin ([4384016](https://github.com/holistics/anfra/commit/438401622ebed2a7d7c7dbdc1b2ebb578351ceb8))
* let data apps configure query cache duration ([96d21b7](https://github.com/holistics/anfra/commit/96d21b77b013fe1386a96ce7718524d111b6f2bc))
* query export uses query cache ([c688b51](https://github.com/holistics/anfra/commit/c688b51be641bd300fdd4c3a83c66c10b5c42bbb))
* apply new query defaults, support weekStartDay ([0561574](https://github.com/holistics/anfra/commit/0561574788d363049732f0d6614424b872ffd3d0))
* **appserve:** replace Reload with the Refresh command ([f2f74a6](https://github.com/holistics/anfra/commit/f2f74a6153b1d33f607091aec5a10d6373cd2953))
* **appserve:** draw Refresh with no detail tooltip ([2d31b75](https://github.com/holistics/anfra/commit/2d31b75ca172ac573eca013c210a3a56df78c33e))
* **cli:** offer cloud servers by region at login ([717037d](https://github.com/holistics/anfra/commit/717037de0a01768f635f7b0e1ba970a90b57d22b))
* **cli:** support nested flags, camelCase, snake_case, kebab-case flags ([02075c4](https://github.com/holistics/anfra/commit/02075c4ce0ebff2d37c51e1efb6851beeda6ba08))
* **cli:** add `anfra logs` ([8f0ec08](https://github.com/holistics/anfra/commit/8f0ec0804f27a68f79fbbac635cb317bb66714a1))
* **cli:** init includes the default config ([cb35f13](https://github.com/holistics/anfra/commit/cb35f13595e7f7973aad8c63b7f165de7294b50f))
* **engine:** support pivot pagination ([abdd9ef](https://github.com/holistics/anfra/commit/abdd9ef2593231aeed8e0ab1deaffb28dba8cce7))
* **engine.query:** carry a result cache's fields in core.query ([593487b](https://github.com/holistics/anfra/commit/593487b09846239e030414e5d25868166b6ef5f8))
* **engine.query:** leave a result cache's fields out of core.query ([26c8c5e](https://github.com/holistics/anfra/commit/26c8c5e157aa863750ecd18c6cff569814fbf36a))
* **sdk:** refresh a Data App from the host, with a Refresh command ([342b105](https://github.com/holistics/anfra/commit/342b105e39170ce59c7a2ba9818ebfb83721e9e4))
* **sdk:** leave the result cache out of core.refresh and the Refresh command ([e20348c](https://github.com/holistics/anfra/commit/e20348ced54485f8ca13fcd0e9660772d3651658))
* **sdk:** run one query alone with query.execute ([8fb912e](https://github.com/holistics/anfra/commit/8fb912e072f4b510e3bb5feeb8161194547ca112))
* **sdk:** attribute requests by the query the frame stamps them with ([3fb4dd6](https://github.com/holistics/anfra/commit/3fb4dd6e4ed9e2384acd8ffa0c7f903ae36dc460))
* **sdk:** support pivot pagination ([1bbf8b4](https://github.com/holistics/anfra/commit/1bbf8b414ff8a01fd0c3e0a8fa9aecd65b40d7b8))
* **sdk:** support configuring query weekStartDay ([88e6dea](https://github.com/holistics/anfra/commit/88e6deabae1dc1ee4841f232df2961a8d0296775))
* **sdk.app:** run every app's queries for the host, and tell it what came from a cache ([f9ae2fa](https://github.com/holistics/anfra/commit/f9ae2fa38686f493ebd3db7b2e5fe415d3497b84))
* **sdk.app:** edit and remove queries, controls and edges at runtime ([c260b31](https://github.com/holistics/anfra/commit/c260b31ffdd406934a6b65b054fc7d8f1f410af9))
* **skills:** teach app.refresh's bustCache and the host's Refresh ([a770b7b](https://github.com/holistics/anfra/commit/a770b7b41ae75dff5c56e563f6ea3ffec585f4ef))
* **skills:** teach query.execute ([7d73481](https://github.com/holistics/anfra/commit/7d73481fec7d106956b96e5ed00cedaf8bb7098f))
* **skills:** teach editing and removing a data app's entities at runtime ([1909535](https://github.com/holistics/anfra/commit/19095353b88375a793ef6f50df02c86c46526600))
* **skills:** design a Data App by default in build-data-app ([c5c7e6b](https://github.com/holistics/anfra/commit/c5c7e6b8ae1f93d3f6eec4274dc1a0709a34bcf9)), closes [holistics/anfra-skills#12](https://github.com/holistics/anfra-skills/issues/12)

### Bug Fixes

* **cli:** report a question canceled with esc as interrupted ([ed4560b](https://github.com/holistics/anfra/commit/ed4560b5150f041e2ac3c02e345ef370e7176d56))
* **cli:** fix results that aren't an object  (e.g. ingest) in the pretty format ([3facaa0](https://github.com/holistics/anfra/commit/3facaa0efa4351b77725cfd8781b782d8362532e))
* **sdk:** drop Refresh's shortcut, which a frame's forwarded key could not run ([19ee28d](https://github.com/holistics/anfra/commit/19ee28dd407c12413ea41a85e14a0dcd3541e303))
* **sdk:** keep a query dirty after fetchMore with an unapplied change ([4d74d17](https://github.com/holistics/anfra/commit/4d74d174db5dc1ce2aaa758e1cbaf3067c2a3fb4))
* **sdk:** stamp the underlying rows' requests with their query ([aad28de](https://github.com/holistics/anfra/commit/aad28def7e9d49599017fe36e9b3137fdf6269f9))
* **sdk:** keep the rows behind a point out of a query's own result in inspect ([1a35cf3](https://github.com/holistics/anfra/commit/1a35cf336154a80d68ca3b1010bbc8e6c668d9ce))
* **sdk:** start a query created again by its name with no requests in inspect ([123e385](https://github.com/holistics/anfra/commit/123e3851989df05300049d6d6535c7be81632acf))
* **sdk:** let the kernel add the query id to a plugin's stamp ([87d29db](https://github.com/holistics/anfra/commit/87d29dbefb065c6e17e38e4b2793da30fd864ccd))
* **sdk.app:** drop work in flight and stale paging when a query is updated ([b9b87fc](https://github.com/holistics/anfra/commit/b9b87fcbcb589f426105fcc13cea39737ba0b0b0))
* **sdk.app:** count edited, unrun and unlinked queries in app.hasChanges ([e61108e](https://github.com/holistics/anfra/commit/e61108eb11081472d6b8202fa9b7413c31f66d87))
* **sdk.app:** leave failed runs and runs in flight out of app.hasChanges ([b7267cb](https://github.com/holistics/anfra/commit/b7267cb110a79c7f443e7722ba05e8ce3ff85db6))
* **skills:** teach app.refresh with no bustCache ([8a0c902](https://github.com/holistics/anfra/commit/8a0c902e346f16cc9497a4bf5566895dbf692b69))
* **skills:** say what app.hasChanges counts and what query.update drops ([f119b4a](https://github.com/holistics/anfra/commit/f119b4ab9c89bce4fe61279a53966248f57ef1f4))
* **skills:** keep the data app API reference to the shape of runtime edits ([04cd059](https://github.com/holistics/anfra/commit/04cd059d9de493bb84e9f7cb24d1b4da80dd9454))
* **skills:** clear the example's charts when a query returns no rows ([02c107c](https://github.com/holistics/anfra/commit/02c107cbfcf78352ce159dd72a59e5fba84c8fae))
* **skills:** drop the web app's DESIGN.md and fix the example's bugs ([1480714](https://github.com/holistics/anfra/commit/14807146a6370469ab25c2a02974ff60a5b7c787))
* **skills:** drop the definitions footer from build-data-app ([47265b0](https://github.com/holistics/anfra/commit/47265b061201c2fb7373e4f9333dedfdd1c6711f))
* **skills:** stop asking for a definitions block on the page ([91a5333](https://github.com/holistics/anfra/commit/91a533314d999441c2becd33dc1f00ceae5b0a8f))

### Build

* take login's cloud servers and support email from manifest.yml ([5503bd8](https://github.com/holistics/anfra/commit/5503bd83c11df82d4605fc3e12cdc191e93831a1))
* anfra-node 0.14.0 - new query input structure and cache key ([7a4a55f](https://github.com/holistics/anfra/commit/7a4a55f0def1bf4dd3f577a0d4fe4c432841eb09))
* replace embedded canal-query with anfra-canal, which includes canal-query and canal-lake ([f5ac163](https://github.com/holistics/anfra/commit/f5ac163f162b5aa4b884accd5f7328fc29c782fc))
* run canal-lake sidecar process via anfra-canal embedded binary ([929fdb0](https://github.com/holistics/anfra/commit/929fdb06507d5a5a95638dbfee0fdb1836155135))
* bump anfra-canal 1.1.0 to support query cache ([a2f2ee7](https://github.com/holistics/anfra/commit/a2f2ee742f42a4f346d46a887c49ce122f86ac33))
* cel-go 0.29 to fix security vulnerability ([0a67e37](https://github.com/holistics/anfra/commit/0a67e3789b31e3b890e3c675dbf2650e2cf589f1))
* bump anfra-canal to 1.1.1 (canal-query 2.26.1) ([92051e3](https://github.com/holistics/anfra/commit/92051e38d9e84337cae277a710b8b334daa23fc3))
## [0.20.0](https://github.com/holistics/anfra/compare/v0.19.0...v0.20.0) (2026-11-11)

### Features

* docs and skills for new publish flows ([08f4c5b](https://github.com/holistics/anfra/commit/08f4c5b5b8645de01877749258bd04cfd5811042))
* **appserve:** show an Alpha badge after the anfra status in the sidebar foot ([1ff1213](https://github.com/holistics/anfra/commit/1ff12139b6f4d52a8e51c2484de4563cc03717b5))
* **cli:** offer an e-commerce sample project in anfra init ([59b7a61](https://github.com/holistics/anfra/commit/59b7a61e5a1d9b3e08c8b61e9cffa5361d742b80))
* **cli:** make the update notice stand out on a terminal ([d4fb450](https://github.com/holistics/anfra/commit/d4fb45040b97305c08bb4b9cca58ab0bf9edcbb7))
* **cli:** improvements to pretty format ([dbc817c](https://github.com/holistics/anfra/commit/dbc817c2b47d92f50c1176b8ec48d083cfa131a3))
* **cli:** add pull command ([aa1a524](https://github.com/holistics/anfra/commit/aa1a524da0441cb35569fbfef3aa481cd7ea13be))
* **cli:** check pull status before publish ([fe6fef5](https://github.com/holistics/anfra/commit/fe6fef5268c4e54893f5a7ac8982cbc9f30de537))
* **cli:** anfra publish status ([e4489fc](https://github.com/holistics/anfra/commit/e4489fc9e7a0a771909b0464258272bac739bdee))
* **cli:** anfra publish --pull ([64d0e0f](https://github.com/holistics/anfra/commit/64d0e0f3d5fe906e0060a4da98fcf9b8782c2c24))
* **cli:** tolerate sub pages for org url ([9ebd872](https://github.com/holistics/anfra/commit/9ebd872d9dd7e9f3b760e8a3136f42a19cb76b23))
* **cli:** warnings for when anfra publish might not be in step with git ([761c676](https://github.com/holistics/anfra/commit/761c67633a44607abf9fbfc39f0ac25f99882f79))

### Security

* bump glob to 14 so minimatch moves to 11 (W46) ([69b3d17](https://github.com/holistics/anfra/commit/69b3d171b67c15ca687558ea48a99eeadaf7c506))
## [0.19.0](https://github.com/holistics/anfra/compare/v0.18.0...v0.19.0) (2026-11-09)

### Features

* **appserve:** write a Data App's runtime errors to anfra.log ([87ee4e7](https://github.com/holistics/anfra/commit/87ee4e78daba731b57e2ba10f0d11d25e68d15ca))
* **appserve:** log each mount of a Data App, with its file's modification time ([0e39ee0](https://github.com/holistics/anfra/commit/0e39ee05d9d4be021eb806cf138c95e8011c2d37))
* **appserve:** opt out of a Data App's log with ANFRA_NO_APP_LOGS ([a9603ee](https://github.com/holistics/anfra/commit/a9603ee2bbde1b4f8a987155a87df79feefcb6b6))
* **cli:** check for updates hourly, not twice a day ([b376f22](https://github.com/holistics/anfra/commit/b376f22fc99bcdd3c81c46aa7045bd8d2ca25185))
* **cli:** point agents at the repo's logs in the AGENTS.md block ([23eb2c3](https://github.com/holistics/anfra/commit/23eb2c30b70c5b6865c4a3f8b1b0204223aca5a9))
* **cli:** init --data-sources ([62f8d9c](https://github.com/holistics/anfra/commit/62f8d9c6a8f84d062aff837a00def3e05493ba2c))
* **cli:** improve some proses and calibrate the design ([3748ad1](https://github.com/holistics/anfra/commit/3748ad1c99af686a569f31fc54c5d14c9816068e))
* **cli:** improve 2nd batch of proses ([87ee410](https://github.com/holistics/anfra/commit/87ee41063b42c45de43d4cf544aa4153b2407205))
* **cli:** improve 3rd batch of proses ([55e7d13](https://github.com/holistics/anfra/commit/55e7d13082aba41499a52eeac5602a74c0ca283d))
* **cli:** improve 4th batch of proses ([6f2344d](https://github.com/holistics/anfra/commit/6f2344d6d5a7ff5f8d93dfb9f6db6931d961191e))
* **cli:** improve 5th batch of proses ([3f97917](https://github.com/holistics/anfra/commit/3f97917e85ea2e3ba7926bd2162a5b0f2be02ebc))
* **cli:** improve 6th batch of proses ([dd49a7d](https://github.com/holistics/anfra/commit/dd49a7d6c68e8ed82fc4970a7652b373f02345ba))
* **cli:** improve 7th batch of proses ([fc82da9](https://github.com/holistics/anfra/commit/fc82da968affcc278eca30be7dcc70bba76e9e2f))
* **cli:** improve 8th batch of proses ([d49dc8b](https://github.com/holistics/anfra/commit/d49dc8b4411d7d49b9021ff44c66485b154385a3))
* **cli:** improve 9th batch of proses ([a87951f](https://github.com/holistics/anfra/commit/a87951f67175b36681114b81b16362399e6d4379))
* **sdk:** report a Data App's runtime errors to its host ([8e479fb](https://github.com/holistics/anfra/commit/8e479fb052f70f594a19fe664ba286643a53a271))
* **sdk:** list a Data App's runtime errors among its panel's problems ([faa4012](https://github.com/holistics/anfra/commit/faa4012204d5fef2fe6d317addc61298d4b448c8))
* **skills:** handle a Data App's errors by scope, and read them in anfra.log ([58c2c0d](https://github.com/holistics/anfra/commit/58c2c0d2331bef64ff52cf15f700c77c709b4e47))
* **skills:** add skill and links to docs ([d1ab32a](https://github.com/holistics/anfra/commit/d1ab32a326229a62ce379443c6c8a8dfd07594d7))
* **skills:** update new AML features - new relationship types, ai_context prop ([451fe69](https://github.com/holistics/anfra/commit/451fe69460b2093d77ff2d7a2e58ad74c29ac401))

### Bug Fixes

* **appserve:** forget stale report windows and log drops when the minute ends ([441bdf8](https://github.com/holistics/anfra/commit/441bdf83a3d510fe13f448ec6e0ee39cd790e475))
* **appserve:** log a Data App's report once, without a request line ([6ec226b](https://github.com/holistics/anfra/commit/6ec226bf34e0617b0e17b4d85a63c2d349a91bdf))
* **appserve:** log a Data App's report under an event, with its message as msg ([00801e2](https://github.com/holistics/anfra/commit/00801e2de1ae03c0d0755b02f33c312491c23a37))
* **appserve:** leave a report's browser time out of anfra.log ([c677b19](https://github.com/holistics/anfra/commit/c677b19c0c26b755ca8c0c618f2461ff923bdaba))
* **cli:** check for update immediately when the clock is moved backward ([618849e](https://github.com/holistics/anfra/commit/618849e60310ec31dd67def2764568d0901f8849))
* **cli:** handle CLAUDE.md symlink ([8bbf29b](https://github.com/holistics/anfra/commit/8bbf29be8e490c4e31413fc6754eb85efd270b8b))
* **sdk:** give runtime errors and console lines their own budgets, held by the host too ([42cf525](https://github.com/holistics/anfra/commit/42cf525a18885c95b4f4085df6755f1a2ca6b0cf))
* **sdk:** point a runtime error only at a query or control the app owns ([f6b6819](https://github.com/holistics/anfra/commit/f6b6819ce68336b1aa0175ad57a27e4233de3b2b))
* **sdk.app:** rerun a failed query on the next execute ([9c46ae3](https://github.com/holistics/anfra/commit/9c46ae378da6bc9a9d2833cee4acbf010f0405c3))
* **sdk.app:** report the failures the SDK catches to keep an app running ([a9fcce5](https://github.com/holistics/anfra/commit/a9fcce5dee9a89b16ea8684190950306dedcd791))
* **sdk.app:** keep a query's loaded pages when a fetchMore failed ([6b4bad8](https://github.com/holistics/anfra/commit/6b4bad869c61e352a5510fa3e47313479b645bd0))
* **sdk.host:** write nothing to the page's console when the host takes its errors ([d25d88c](https://github.com/holistics/anfra/commit/d25d88c6f7ac93194e4a3214538f81b6582bd0d4))
* **sdk.host:** name the definition's lines in a frame's stack ([c1cd062](https://github.com/holistics/anfra/commit/c1cd0624126acc1c3af86073241bfbbf1a4c9785))
* **sdk.host:** name the frame script anfra-sdk.js in devtools and stacks ([83b386a](https://github.com/holistics/anfra/commit/83b386aea82d0eeee7f441d1b555873e600f0f88))
* **skills:** read a Data App's log from its last mount, and its stack lines ([d70e50a](https://github.com/holistics/anfra/commit/d70e50ae87c6517275ea543d94f829edf0b5a7f8))
* **skills:** name the SDK's stack frames anfra-sdk.js ([9204594](https://github.com/holistics/anfra/commit/9204594e2865b2e37ea5d8814d3e2ac980fbcb35))
* **skills:** read a Data App's log lines by event ([3a538d8](https://github.com/holistics/anfra/commit/3a538d8d07925396bb060739e88105a23910bf0b))
* **skills:** read a Data App's errors by their new kinds ([24ede33](https://github.com/holistics/anfra/commit/24ede3302a6f2d474dc662278a670d3441568e3c))
* **skills:** read request_id, and an empty log, in a Data App's log ([66f98c1](https://github.com/holistics/anfra/commit/66f98c18e0e588e7851dfd144b2b895a4f5e2482))
* **skills:** read a Data App's log first when the user reports a problem ([e802f3c](https://github.com/holistics/anfra/commit/e802f3c664a546b5ca0a6293b674d11856a2b1ec))
* **skills:** name validation_failed for what a control or cross-filter adds wrong ([4e9d01c](https://github.com/holistics/anfra/commit/4e9d01c86b199f938ed5622a5b4f3e8b1b224299))

### Build

* bump canal-query 2.24.0 ([d7644fc](https://github.com/holistics/anfra/commit/d7644fc98fed355e8aec42c93e46e7b1d8a31fdf))
## [0.18.0](https://github.com/holistics/anfra/compare/v0.17.0...v0.18.0) (2026-11-05)

### Features

* **cli:** init anfra console ([a8ae4f8](https://github.com/holistics/anfra/commit/a8ae4f815a3aba3cf0e8f55fc5d98c20c02b7979))
* **cli:** console colors ([1189025](https://github.com/holistics/anfra/commit/1189025870b0f36c2c34460054159378de47f61d))
* **cli:** indent YAML with 2 instead of 4 spaces; indent JSON when in console ([2287e43](https://github.com/holistics/anfra/commit/2287e432bdd72a4780671bbd6162f75a9fbcc28f))
* **cli:** persist console history ([ca30352](https://github.com/holistics/anfra/commit/ca30352990dfde2adcf8651099f6a6843550db05))
* **cli:** console notices ([b45609b](https://github.com/holistics/anfra/commit/b45609b803dd2564d55e1f54c479694308ccf09c))
* **cli:** console text modes ([3830039](https://github.com/holistics/anfra/commit/3830039127c0241cd9a01ecfad58f4f6d5cd40da))
* **cli:** run server behind console ([feb9f04](https://github.com/holistics/anfra/commit/feb9f040b42bd0eb584502617ba494d54801e75a))
* **cli:** pretty output for query in console ([dd3c6bc](https://github.com/holistics/anfra/commit/dd3c6bcb113f351bbff2b1c6bc34eb77ab489f20))
* **cli:** prettify all commands and errors in console ([c048613](https://github.com/holistics/anfra/commit/c048613179b101e2293e75652ae60c6f63f3f527))
## [0.17.0](https://github.com/holistics/anfra/compare/v0.16.0...v0.17.0) (2026-11-04)

### ⚠ BREAKING CHANGES

* **sdk:** QueryError, PermissionError and TransportError are
gone. Branch on err.code and err.scope instead of err.name:
PermissionError is code forbidden or unauthenticated, TransportError
is scope server, QueryError is query_invalid or query_failed.
ValidationError stays for declarations, with code
declaration_invalid. A plugin refuses a malformed call with
invalidRequest() rather than ValidationError.
* **cli:** include repo info in anfra status

### Features

* add --schema flag and revamp check to subcommands ([afa0b65](https://github.com/holistics/anfra/commit/afa0b652be6669bd5655112ac02f081870ba2f96))
* **appserve:** draw the sidebar and header as anfra Cloud does ([101dd83](https://github.com/holistics/anfra/commit/101dd83ba2b6da2558dee09bb1d3d8d1b3b35a0c))
* **appserve:** install the view-underlying-data plugin ([42e2ed9](https://github.com/holistics/anfra/commit/42e2ed9a82f5d037208e5d6fd8b260b7bc30f841))
* **appserve:** search apps and commands in a command dialog ([9594c18](https://github.com/holistics/anfra/commit/9594c18875f478f708d2fc2b0d43c16ea601d5a7))
* **appserve:** set up tailwind and shadcn-vue ([45ecf15](https://github.com/holistics/anfra/commit/45ecf1560933f9a8c273d737afa3167baf01f1e7))
* **appserve:** show the anfra logomark, as anfra Cloud does ([d90e593](https://github.com/holistics/anfra/commit/d90e5932a4646cea7befff305dabd8daf09e9629))
* **cli:** built-in jq ([108dfb8](https://github.com/holistics/anfra/commit/108dfb8425c4d5d88db8e5f8dbc66ca739170d27))
* **cli:** formalize CLI error codes ([a4dfe8f](https://github.com/holistics/anfra/commit/a4dfe8f87e9ed256e466087dc1a6f4fcb60b454b))
* **cli:** include repo info in anfra status ([56b147d](https://github.com/holistics/anfra/commit/56b147deeb8cf8867d50990524fe0ee29baddf0e))
* **cli:** pretty and structured output for anfra update ([bc84320](https://github.com/holistics/anfra/commit/bc84320a4225ed843e872526e825c6ad18393b22))
* **cli:** publish --list to leave room for publish --check later on ([e7aa866](https://github.com/holistics/anfra/commit/e7aa86681b2ad6f48e2ca9859cbe576fa509e2af))
* **cli:** structured output for agent setup ([69c480e](https://github.com/holistics/anfra/commit/69c480ef27ddba4bcc522e426eeaf86e367765af))
* **cli:** structured output for auth ([8ffd3dc](https://github.com/holistics/anfra/commit/8ffd3dce94cd708eb0e2c49ce6453657630292ea))
* **cli:** structured output for init ([87509d6](https://github.com/holistics/anfra/commit/87509d6ae6f0498cc240d16557212c3d92e1b5c3))
* **cli:** structured output for publish ([98cc6d1](https://github.com/holistics/anfra/commit/98cc6d13de40ca18e53ae14619febec39b3ed9da))
* **cli:** support json output format for commands ([9cc0695](https://github.com/holistics/anfra/commit/9cc06955fe9ac4dfeef11e64d6f29fd2120f874b))
* **design:** add a small tab list, with a 2px track ([bd6dee4](https://github.com/holistics/anfra/commit/bd6dee4836d34d54f3127444a394e9ba4592d62b))
* **design:** add the class layer and lucide icons for core ([61ed549](https://github.com/holistics/anfra/commit/61ed549d506fe6b93f5d1eebe380f23dec61780f))
* **design:** add the kbd group, and the shortcut and casing rules ([ebfd813](https://github.com/holistics/anfra/commit/ebfd81304f4072599d3ad1e8a7aa1ed246e67708))
* **design:** draw an app as Cloud does, and add the open folder ([5bb4774](https://github.com/holistics/anfra/commit/5bb4774bb51011aeeaf966cc19208c7cb3483cee))
* **design:** edge inputs as buttons, and menus with a ring shadow ([6907169](https://github.com/holistics/anfra/commit/69071699ec5eb722afed932f2854fcce22b6079d))
* **design:** give controls under 32px the md corner ([ecc8581](https://github.com/holistics/anfra/commit/ecc8581c19697a1413552e03509cc2f22c09e640))
* more version mismatch warnings ([74d39a8](https://github.com/holistics/anfra/commit/74d39a87e936d03ec341aa8e5c795e4aa7118768))
* revamp log msg to event for anfra-node ([e6b7212](https://github.com/holistics/anfra/commit/e6b721204138d28fe6f555135184c06e2d9bae09))
* **sdk.common:** log an error the bridge hides where it was raised ([c5dad57](https://github.com/holistics/anfra/commit/c5dad578f8da89940103e1393a0981fc536235a1))
* **sdk:** add the view-underlying-data plugin, a point's rows in a modal ([4e2a246](https://github.com/holistics/anfra/commit/4e2a2461c41216429af817af7fbdd3596d4c2483))
* **sdk:** carry a failed request's id on the SDK's errors ([59f250c](https://github.com/holistics/anfra/commit/59f250c70cbda191f35a8c662ad1d1e3664e4892))
* **sdk:** draw plugin tabs with anfra's class layer and lucide icons ([ac4129c](https://github.com/holistics/anfra/commit/ac4129c4d976d47bd0474f3b7b0ece3d1c12cede))
* **sdk:** drop the measure column from underlying data, and title it by the point's value ([4843668](https://github.com/holistics/anfra/commit/48436685eb40ccd83e973a5b70bf31ffcfe0c699))
* **sdk:** give a Data App's errors the API's shape ([3988fd6](https://github.com/holistics/anfra/commit/3988fd655ec834292b7d355d6cf75235c2cf80d1))
* **sdk:** name a point's measure in query.menu, and give plugins a query's request ([a634edb](https://github.com/holistics/anfra/commit/a634edb9504f7d3e0aca3fe77e69bcb94b8acc83))
* **sdk:** show the point's value in the underlying data's title ([b4ac707](https://github.com/holistics/anfra/commit/b4ac707211488da4f8360b3b17395a95cd68363b))
* **shared:** make httpkit.Serve drain configurable ([7dd7206](https://github.com/holistics/anfra/commit/7dd7206f17108f29eff5821717d123e5dcaa4684))
* **shared:** when otel exporter is disabled, still generate local traces ([53fa5aa](https://github.com/holistics/anfra/commit/53fa5aa6ed093f875ec7e910919dc6d4b2f441da))
* **skills:** minor updates ([2b096ca](https://github.com/holistics/anfra/commit/2b096cab76c952b8a778ffbae9c3d88d17ac0173))
* **skills:** name a relationship in with_relationships ([64c884f](https://github.com/holistics/anfra/commit/64c884f570dda064ff927b4270a7378795683505))
* **skills:** name the point's measure in query.menu ([4100913](https://github.com/holistics/anfra/commit/41009133a928917fd129f19c7c52e8eee2058e16))
* **skills:** read a filter's value, guard late libraries, find server errors ([0cc1220](https://github.com/holistics/anfra/commit/0cc1220fb1b95b6462a51ec99f3f434c0627bc18))
* **skills:** say what requestId and a throwing subscribe() listener do ([03af9b2](https://github.com/holistics/anfra/commit/03af9b2322d5dc2480b4dfa9e32988408554c3c0))
* **skills:** teach a Data App's errors by code and scope ([92a98b9](https://github.com/holistics/anfra/commit/92a98b99268d8d31f54d486e3b71a56fdb9f5f9c))
* turn log `msg` into `event`, leaving `msg` for readable messages ([4585e02](https://github.com/holistics/anfra/commit/4585e02d81f846d9cd5f9c15e08e14dccdbc3776))

### Bug Fixes

* **appserve:** colour the logomark from a design token ([f1a0f94](https://github.com/holistics/anfra/commit/f1a0f94e743d754ff951d800ac62cd17d018fd0e))
* **appserve:** let an open menu take escape, and leave the panel open ([a40e13d](https://github.com/holistics/anfra/commit/a40e13d672fba43ae150b7114fa4832d88db3882))
* **design:** give a tab list in a well the pressed layer for its track ([53198c6](https://github.com/holistics/anfra/commit/53198c68b386c3ae527b18bf3f9047d5c56f5192))
* **design:** give a wrapping field its input's read-only and disabled looks ([eb3376f](https://github.com/holistics/anfra/commit/eb3376f035e0f8a8458b6f27e955f21b92dd749f))
* **design:** give dark mode its own fills, lighter than their ground ([a8d4341](https://github.com/holistics/anfra/commit/a8d43414f4a2a55e61b5bd4926bb6e206f8adf29))
* **design:** keep a tab's corner concentric with its list's ([c56e68a](https://github.com/holistics/anfra/commit/c56e68a99b7e2306084561e3eb2e0ed5b6ce34e2))
* **design:** make a badge holding one icon square ([2e5198a](https://github.com/holistics/anfra/commit/2e5198a346625d66645eb2590b3a8860278a1dc9))
* **design:** make every nested corner concentric, and even the tab track ([3311bb2](https://github.com/holistics/anfra/commit/3311bb29e3dffb9ac17417312047e0586d926092))
* **design:** pick Cloud's icons for pick, inspect and a table ([880e500](https://github.com/holistics/anfra/commit/880e500e83b0743db7baf57b7dbbca1655e48ac3))
* **design:** size a button and a tab by their border box, and disable a tab by aria too ([c6cd07e](https://github.com/holistics/anfra/commit/c6cd07e1230db91807dc7cea736a9b19e0907a04))
* **engine.query:** run queries in UTC or GMT ([88d29a1](https://github.com/holistics/anfra/commit/88d29a1d67bb820c977ed81fbd2c84d2fcf89655))
* **sdk.api:** fail a stream line that is not an event as a transport error ([e2cc170](https://github.com/holistics/anfra/commit/e2cc1702ee3b46ebb6cffbfebc04052a3016c086))
* **sdk.app:** keep a throwing subscribe() listener out of the queries ([846c382](https://github.com/holistics/anfra/commit/846c38284cbc820ffc4620b34ee9a9fe2ac5f27a))
* **sdk.app:** log a query's error the app is not shown ([ed0d8af](https://github.com/holistics/anfra/commit/ed0d8af4ddde711e0d0d3ca75410d462e74397ac))
* **sdk.common:** recognise the SDK's errors by one check, a subclass's and another copy's too ([161f0cc](https://github.com/holistics/anfra/commit/161f0ccec194ffb0e3a92cdadcfa2fc66826a0cf))
* **sdk:** give the tabs' tooltip their colours ([3ce6be5](https://github.com/holistics/anfra/commit/3ce6be57e2cd6873065dcc5ba87d57aa22c46692))
* **sdk:** hide load more once every row is in, and say so ([7b1d398](https://github.com/holistics/anfra/commit/7b1d3983475bee128dd4fa1016c216ab7115f433))
* **sdk:** keep a host's failure to save a rendering as it is ([b1cb3bf](https://github.com/holistics/anfra/commit/b1cb3bfcb27c93c9c382e883eee6fe0f118d4928))
* **sdk:** keep a query's own declarations in its underlying data ([c63d156](https://github.com/holistics/anfra/commit/c63d1563c965fe9ac929617b7792d8a8c73d9950))
* **sdk:** keep a query's own filters in its underlying data ([0a75c3c](https://github.com/holistics/anfra/commit/0a75c3c1e84e98136f7076291373f0235ac30190))
* **sdk:** name the kernel's request call queryRequest ([af92d88](https://github.com/holistics/anfra/commit/af92d884cebc5addc5b99462c485339e8fbeb51c))
* **sdk:** offer to try again when underlying data fails to load ([ea3c57f](https://github.com/holistics/anfra/commit/ea3c57f16894d36ddbd8f59d15db4097d801d745))
* **sdk:** send a point's condition on a query-declared field as AQL ([ba1a013](https://github.com/holistics/anfra/commit/ba1a0136b3a0eda402b1784a90f9c9738d14e894))
* **sdk:** sort underlying rows by every dimension, so pages don't repeat ([8538dfa](https://github.com/holistics/anfra/commit/8538dfae283b61ed3bbab94f113b275e9f6714e2))
* **sdk:** warn of every dimension a point has no condition on ([b844cad](https://github.com/holistics/anfra/commit/b844cadb891f85ab98c29c8d4d014b42eeb8b3d0))
* **sdk:** wrap a long cross-link, and keep a section's count on one line ([34e7d23](https://github.com/holistics/anfra/commit/34e7d23a479ae92c447c02fdd9c177eec2bc73f8))
* **skills:** clarify wording in the feedback corrections ([9caa1c8](https://github.com/holistics/anfra/commit/9caa1c87c3d0cb64555e4f6d19efc737a09ff58e))
* **skills:** find anfra serve's log with anfra status ([6f5b4ca](https://github.com/holistics/anfra/commit/6f5b4caa548c8ba622853bcd398d69a139cdfb02))
* **skills:** fix knowledge and examples for filters on aliases ([c34cfcf](https://github.com/holistics/anfra/commit/c34cfcfa4edb19344328ad00576b3529bb074783))
* **skills:** say an inactive relationship is off, not optional ([ef4e55f](https://github.com/holistics/anfra/commit/ef4e55f5edb0e2c0848382d887eef50de8b847dd))

### Build

* **deps:** keep one lightningcss, the version vite already brings ([ea8a68e](https://github.com/holistics/anfra/commit/ea8a68e731cfbbf30fafc5e3c607a759040fbd25))

### Security

* bump fast-uri to 3.1.9, drop its stale override (W45) ([80c41f3](https://github.com/holistics/anfra/commit/80c41f3747326841a1a3b06a3bef949d0be36a49))
* bump Go to 1.27.3 for the eMudhra CA compromise (DSO-1415) ([7538f45](https://github.com/holistics/anfra/commit/7538f4564b42ffaab10d050cbcf23a26d8db8fa6))
## [0.16.0](https://github.com/holistics/anfra/compare/v0.15.1...v0.16.0) (2026-10-30)

### Features

* bump anfra-node to 0.12.0 ([91b1dd3](https://github.com/holistics/anfra/commit/91b1dd3779bc93182ff496f6b8d855a5bcf341fc))

### Security

* **cli:** refuse a symlinked .gitignore in anfra init ([d1105db](https://github.com/holistics/anfra/commit/d1105db101a6f0b9e2d6b97157a33abfbd91a3d8))
* put sidecar sockets in a private temp directory ([11f8af1](https://github.com/holistics/anfra/commit/11f8af1b5b86776c806ae980044d3b9935e7b07a))
* run canal-query on a unix socket ([1625681](https://github.com/holistics/anfra/commit/1625681cf13288ae4490a6040e1d1e7fa1d50e6d))
## [0.15.1](https://github.com/holistics/anfra/compare/v0.15.0...v0.15.1) (2026-10-30)

### Features

* **cli:** show release notes after anfra update ([44b615f](https://github.com/holistics/anfra/commit/44b615f9571a20889d6d64222868e1f4c77a0e75))
* inject skills notice into help after multiple errors ([7d17a40](https://github.com/holistics/anfra/commit/7d17a4097c529350954259b7bc2f85e3bb8d39fa))
* mention docs in AGENTS.md ([5fef3a6](https://github.com/holistics/anfra/commit/5fef3a6dfee4e2c0f43218377a591abdc83ed00f))
* **shared:** support request-scoped stateless MCP serving ([15cab4c](https://github.com/holistics/anfra/commit/15cab4c7e1cb3ce2a155e9eca7ec2d652e74bd42))
* various improvements to agent setup ([b72cfd4](https://github.com/holistics/anfra/commit/b72cfd46dd4779a7cebe2d5e806af9593189293d))

### Performance Improvements

* **shared:** reuse the stateless MCP HTTP handler ([5513c75](https://github.com/holistics/anfra/commit/5513c7591768cddb341a99bdf60ef3045011a691))
## [0.15.0](https://github.com/holistics/anfra/compare/v0.14.2...v0.15.0) (2026-10-30)

### ⚠ BREAKING CHANGES

* **skills:** prefix skill names with anfra- to prevent collision with global agent skills
* **engine.validate:** core.validate refuses more than 100 globs (maxItems).

### Features

* anfra agent commands ([005608a](https://github.com/holistics/anfra/commit/005608a4b6385f2ebabecbe09f608bd59a53af70))
* anfra version --skills ([08329f1](https://github.com/holistics/anfra/commit/08329f193f300ade377d3b44cb474dcb9b65a747))
* **cli:** warn if anfra serve is running a different version ([e3fed0c](https://github.com/holistics/anfra/commit/e3fed0c94587b06c717855c7eda864a8a15fe266))
* **engine.validate:** take at most 100 globs ([61b0b80](https://github.com/holistics/anfra/commit/61b0b80f8a8dc0fbad7000623f56125e2189bc2e))
* fetch latest skills version ([2a16986](https://github.com/holistics/anfra/commit/2a1698607d3197188985387997a5db60611782c5))
* set up AGENTS.md ([25d41c3](https://github.com/holistics/anfra/commit/25d41c3b71813821d623046ad4a8eb0fd3fa179c))
* **skills:** prefer writing AQL by self ([9334ad8](https://github.com/holistics/anfra/commit/9334ad8a05e7176953eff1a3a9ffade03a881dd2))
* **skills:** prefix skill names with anfra- to prevent collision with global agent skills ([bc70675](https://github.com/holistics/anfra/commit/bc706756ea13952e5513713792efe8eace5b5c81))
* **skills:** stamp versions in skills ([c489a9b](https://github.com/holistics/anfra/commit/c489a9bfd3866f785f47d58f8c009be871290828))
* **skills:** update installation README ([bd5a582](https://github.com/holistics/anfra/commit/bd5a58298bfe0d68e664d38a6acb245f931bf45e))
* **skills:** use new agent check commands ([53f07d2](https://github.com/holistics/anfra/commit/53f07d264f6186246b4161109d3ab39502dd0adb))
* update notices for skills ([173f990](https://github.com/holistics/anfra/commit/173f99068bd17987ac9ff43e220f168b7d3cc823))

### Bug Fixes

* **cli:** avoid using github api to avoid ratelimit, and fix related error messages ([a52d5f9](https://github.com/holistics/anfra/commit/a52d5f94bbf3bcf094fa58f68099f62c4de013aa))
* validate now reports unmatched paths ([8a453ad](https://github.com/holistics/anfra/commit/8a453ad26c9233edaa5de4e46e4722c06349639e))

### Build

* move skills build to anfra repo ([225363f](https://github.com/holistics/anfra/commit/225363f6af7f3e49ce6f8fff5c497bb9d5ab1cef))
## [0.14.2](https://github.com/holistics/anfra/compare/v0.14.1...v0.14.2) (2026-10-30)

### Features

* **appserve:** wear @holistics/anfra-design's tokens, fonts and type ([0530e9a](https://github.com/holistics/anfra/commit/0530e9a8d3624df9ccd53a151c2a80888d559db8))
* **design:** add @holistics/anfra-design, one design language for core and Cloud ([77b2790](https://github.com/holistics/anfra/commit/77b27904fcd9ba2ca00253faf4aa045e0026a430))
* **sdk.common:** give plugin UI anfra-design's tokens, and one mapping to them ([5125a4a](https://github.com/holistics/anfra/commit/5125a4a40e8f3232a1f9117b9dd95bdaf9845015))
* **sdk.host:** move pick into the panel's strip as a panel command ([7a4312f](https://github.com/holistics/anfra/commit/7a4312fe37a8074ac7df531a1252e2bda9adba25))
* **sdk:** draw inspect's states with the theme's hover, sunken, selected and status tokens ([a8ef627](https://github.com/holistics/anfra/commit/a8ef62791dbc7b7d41bb0d3bf73e81280fcb878f))

### Bug Fixes

* **appserve:** draw the palette's on mark in the accent's text colour ([8220549](https://github.com/holistics/anfra/commit/8220549013891db669c2f55e120da8d287e46658))
* **design:** give type.css every spacing scale DESIGN.md names ([04ac184](https://github.com/holistics/anfra/commit/04ac18415710ff256360072a988d029d92bf6ed9))
* **sdk.app:** fall back to anfra-design's light colours in the app's menus and modals ([9dc2e61](https://github.com/holistics/anfra/commit/9dc2e61c8a200f13c00e81437b071ebc6f6aa885))
* **sdk.app:** round the plugin layer's surfaces at xl, the theme radius plus 4px ([a7ab76f](https://github.com/holistics/anfra/commit/a7ab76f7fe830b0a1865291b960c55a000658455))
* **sdk.common:** mix the newer theme tokens from a host's older ones ([b66aaf6](https://github.com/holistics/anfra/commit/b66aaf6ac3e88e14670db50c78c42369d18203da))

### Security

* bump vitest to 4.1.12 for @vitest/mocker (W44) ([d351b47](https://github.com/holistics/anfra/commit/d351b474a00f50b0444f56e831568eff26f82d25))
## [0.14.1](https://github.com/holistics/anfra/compare/v0.14.0...v0.14.1) (2026-10-28)

### Bug Fixes

* **engine:** bump to support relative path in semantic catalog ([2e27130](https://github.com/holistics/anfra/commit/2e2713080c1d41800173423c4ee6f1eaaf4bb8c3))
## [0.14.0](https://github.com/holistics/anfra/compare/v0.13.5...v0.14.0) (2026-10-28)

### ⚠ BREAKING CHANGES

* **sdk:** inspect logs the frame's calls, and gets a rich Queries tab
* **sdk:** the inspect.watch, inspect.highlight, inspect.locate
and inspect.pick calls and the inspect.snapshot and inspect.picked
events are gone; use mounted.panel instead.

### Features

* **appserve:** a command palette over the shell's and the plugins' commands ([587a914](https://github.com/holistics/anfra/commit/587a914c65d3994115efc11984b1b236e8783cfe))
* **appserve:** draw the plugins' commands and panel tabs, dropping the Vue inspector ([463281a](https://github.com/holistics/anfra/commit/463281a7226a28070c30b5c74c40694ea6a64609))
* **appserve:** group the panel's tabs that don't fit behind a More tabs menu ([28dc60d](https://github.com/holistics/anfra/commit/28dc60d962f538b8069a53cf012a3652bd4bf233))
* **appserve:** scan-search for Inspect, and an icon before each panel tab's title ([40ea3f3](https://github.com/holistics/anfra/commit/40ea3f36a1535ca0ca1e73aae3b5b7be9767783d))
* **appserve:** the palette in the sidebar, Reload first, and a Download menu for render's commands ([fdedde4](https://github.com/holistics/anfra/commit/fdedde4ae1505f9095976bcb07574a2f14b3e848))
* **sdk.host:** add command and tab contributions from plugins and the host ([e5b53ee](https://github.com/holistics/anfra/commit/e5b53ee13e7dc98c9a285f9b2ce3a39d39206a5b))
* **sdk.host:** give a tab its mount, and a mount its reader and datasets ([6cdf0f1](https://github.com/holistics/anfra/commit/6cdf0f13ad3c22cd57a5cf9eeca9ce82089db79c))
* **sdk:** a menu on blocks and on query rows, and modals and popovers in the frame ([7af77df](https://github.com/holistics/anfra/commit/7af77df2853f411d1412f40f8d7033dcb833321a))
* **sdk:** give every mount a panel, with the frame's snapshot, pick and highlight ([aac3027](https://github.com/holistics/anfra/commit/aac3027d9906075a9aa61de550f6f314f6438c30))
* **sdk:** hover tooltips in inspect's tabs, in place of click popovers and native titles ([91c0ce3](https://github.com/holistics/anfra/commit/91c0ce370784117728083cc62d89b4ee6ce4611c))
* **sdk:** inspect logs the frame's calls, and gets a rich Queries tab ([4178c56](https://github.com/holistics/anfra/commit/4178c560d80ac4a62c70cb8c1b7de770209212a9))
* **sdk:** inspect's Data tab, each query's latest rows, with a CSV download ([b078641](https://github.com/holistics/anfra/commit/b07864177f11b26bb5a785af2bd8935be0fe4d3a))
* **sdk:** inspect's Declaration tab: counts, checks, the code and the wiring ([5fb21bb](https://github.com/holistics/anfra/commit/5fb21bb12ed96e5714f33fcd3141f6dbea248663))
* **sdk:** inspect's Overview tab, where the panel opens: trust, issues, changes ([003878d](https://github.com/holistics/anfra/commit/003878de79e3daee57eb79834becda688df7295a))
* **sdk:** inspect's Structure and Data tabs and its Inspect command ([7ed89d8](https://github.com/holistics/anfra/commit/7ed89d8b798b59a27ba149e9792b3c4635922b5c))
* **sdk:** inspect's tabs as tiles, with type icons and one type scale ([5b721a9](https://github.com/holistics/anfra/commit/5b721a94608de000ffcf99357c1632ccf9ff7e4f))
* **sdk:** lineage's graph of the page and its layered layout ([5e078bf](https://github.com/holistics/anfra/commit/5e078bf2eb38641b4bcf0608708e6e6def22d807))
* **sdk:** lineage's Lineage tab, a canvas of where the page's numbers come from ([2a170e2](https://github.com/holistics/anfra/commit/2a170e20218b89e0324c34953186fdb5c6de0b89))
* **sdk:** put Lineage after Queries, and draw it as a fork ([b5bad3f](https://github.com/holistics/anfra/commit/b5bad3f42f79f9813b2f0aedd248380840decbdb))
* **sdk:** render offers Download as PNG and PDF as commands, which appserve draws ([6297dba](https://github.com/holistics/anfra/commit/6297dbaa1e0c6ca7a070de244bcaf99cacbd75ae))
* **sdk:** run commands by shortcut, forwarded from the frame ([51105e0](https://github.com/holistics/anfra/commit/51105e03db19ebc25f6ea14c5e120478ea9d3c0c))
* **sdk:** show a declaration as its JSON, with its AQL highlighted across its lines ([97a9981](https://github.com/holistics/anfra/commit/97a9981ea0e267d1a61f4c454dcaf12337d31f71))
* **sdk:** show a query in Lineage from its row in Queries and its card in Data ([fa0fdcf](https://github.com/holistics/anfra/commit/fa0fdcf2e01d7534868a0be468e4e0b5751ea7be))
* **sdk:** show a query or a node in Lineage from inspect's tabs ([d89e3fa](https://github.com/holistics/anfra/commit/d89e3fad9517b421ffcf0ab0e1bace3f21236c0b))
* **sdk:** show a query's signature as the Declaration shows its JSON ([1c0d9cf](https://github.com/holistics/anfra/commit/1c0d9cf77887b95daaeace85ffb5358e12d22db6))
* **sdk:** theme tokens for plugin tabs, the plugin layer and Anfra.theme ([4c5f0a9](https://github.com/holistics/anfra/commit/4c5f0a90df8fbcf0011e6ee91d493e0d202f79d5))

### Bug Fixes

* **appserve:** drop a Data App's mount when it goes, and redraw the panel for the next ([25babb3](https://github.com/holistics/anfra/commit/25babb381ca476d5f8540af22b2ccf7f05021c1a))
* **appserve:** keep commands for the page's menu out of the toolbar ([9b9aab4](https://github.com/holistics/anfra/commit/9b9aab4ce1012f960e4ea37217df805e3e92dbf7))
* **appserve:** let the panel's tab strip scroll when its tabs don't fit ([d4e2703](https://github.com/holistics/anfra/commit/d4e27037bd810b15afeb85939c37292d1b0d44c5))
* **appserve:** open the More tabs menu leftward, so the window doesn't cut it off ([8a981c9](https://github.com/holistics/anfra/commit/8a981c9942fb37215e695ddb42c6ada87878e213))
* **sdk.app:** keep the browser's menu when no frame item applies ([b9a1fc6](https://github.com/holistics/anfra/commit/b9a1fc66024be1261628fa855dd4efcb89c85d65))
* **sdk.host:** check a snapshot's every node, and open pick mode at a tab ([344714a](https://github.com/holistics/anfra/commit/344714a1e37aa4c5215c97117d3b8b6871edf503))
* **sdk.host:** hold a forwarded shortcut to the frame's calls ([ba547aa](https://github.com/holistics/anfra/commit/ba547aac5139eddf338271cc67c7e9f8176619a9))
* **sdk.host:** keep the policy ahead of a definition's scripts however it starts ([9d7825d](https://github.com/holistics/anfra/commit/9d7825d8dc0b44f7f34c8a29a4a55318a64366b7))
* **sdk:** always show a section's chevron ([2375e44](https://github.com/holistics/anfra/commit/2375e448cc71d9f4b2427da59d9bbb6121af84f6))
* **sdk:** centre the lineage legend's button ([029a8ea](https://github.com/holistics/anfra/commit/029a8eabb6bbfde864e5f0978e6b48547c3ae567))
* **sdk:** draw the frame's menu, modal and popover in the top layer, and keep a modal's page inert ([89caf2c](https://github.com/holistics/anfra/commit/89caf2ccb6fa2f1ad0b1c479070fecae90398ce2))
* **sdk:** give a popover a close button, and focus so Escape closes it ([387a095](https://github.com/holistics/anfra/commit/387a0954ca86e76e0c09f78bfe08ec6977c88f2c))
* **sdk:** inspect's tabs at 13px, as before ([fe44852](https://github.com/holistics/anfra/commit/fe4485278f81caf0a8f189c660927b8cd17f4cc0))
* **sdk:** keep Download disabled while the frame draws ([acd0515](https://github.com/holistics/anfra/commit/acd0515ec16129c053e5828aed2901e4a81f8577))
* **sdk:** keep the page's scrollbar room under a modal, and open popovers on a side ([702b6bd](https://github.com/holistics/anfra/commit/702b6bda870c9d39fe3dc68b3f1e83473e115cbe))
* **sdk:** mute only Structure's labels, not Queries' app sections ([663528a](https://github.com/holistics/anfra/commit/663528aec7e1014bb8347d402f7b4b7ef56dad1e))
* **sdk:** one highlight in the menu, moved by the pointer and the arrows ([e66dc6e](https://github.com/holistics/anfra/commit/e66dc6e48c66b20872b3dde2756eabbbb95b9246))
* **sdk:** open lineage's Show menu in the top layer, inside the window ([8276a15](https://github.com/holistics/anfra/commit/8276a15cbba0877fc57d6c594deb0abbf84aee2d))
* **sdk:** put inspect's popovers in the top layer, kept inside the window ([0afdcd1](https://github.com/holistics/anfra/commit/0afdcd1bb7ab40cb34962b36875e631f3a2beb4c))
* **sdk:** set apart the queries and controls a declaration check names ([e3862a1](https://github.com/holistics/anfra/commit/e3862a1be2b70b6aa8a51156e994bcf8223c54ba))
* **sdk:** space Data's tables apart ([411e99d](https://github.com/holistics/anfra/commit/411e99d8cecd284126b080d8dd53ec992cdceef5))
## [0.13.5](https://github.com/holistics/anfra/compare/v0.13.4...v0.13.5) (2026-10-28)

### Features

* **engine.sidecar:** bump anfra-node to support lookml and improve search ([f3cefa9](https://github.com/holistics/anfra/commit/f3cefa9f6032c6ac77aef56f146136903dead46f))
* **engine:** improve search command output in CLI ([851ba1c](https://github.com/holistics/anfra/commit/851ba1cc2677ade479ec0c0c9d52a65fff572d49))
* **engine:** make search accept offset and limit ([f010016](https://github.com/holistics/anfra/commit/f0100165af84e7fe0934471d6b9bbc6ce241f5c1))
## [0.13.4](https://github.com/holistics/anfra/compare/v0.13.3...v0.13.4) (2026-10-26)

### Features

* dedup nested error messages ([f620318](https://github.com/holistics/anfra/commit/f6203185fa6245f6e854c0e24406f8c5ab11e4ed))
* expose and log internal errors (toggleable by env flag) ([e2755f7](https://github.com/holistics/anfra/commit/e2755f74c4b9beafc0e92e21bf749421471fba2f))

## [0.13.3](https://github.com/holistics/anfra/compare/v0.13.2...v0.13.3) (2026-10-22)

### Bug Fixes

* **sdk.app:** take a host's messages from its origin, not only the parent ([9525df4](https://github.com/holistics/anfra/commit/9525df44ddb11efe587503c50308657b6291f331))
## [0.13.2](https://github.com/holistics/anfra/compare/v0.13.1...v0.13.2) (2026-10-21)

### Bug Fixes

* **engine:** fix engine version when being imported ([7ab0774](https://github.com/holistics/anfra/commit/7ab0774daabf4cb01ced5428f445d6d913c09c30))

### Performance Improvements

* **cli:** reduce motherduck cli calls ([af754e0](https://github.com/holistics/anfra/commit/af754e02c47a245aab65acd95ef9b32e6373f979))
## [0.13.1](https://github.com/holistics/anfra/compare/v0.13.0...v0.13.1) (2026-10-21)

### Features

* **cli:** read an org's allowed Data App origins from anfra Cloud ([efe50a0](https://github.com/holistics/anfra/commit/efe50a0f1bcbd67de53552f13462ef7c325a75b5))
* **cli:** warn on publish of Data App origins the org does not allow ([032966f](https://github.com/holistics/anfra/commit/032966f1e7a38f2c95a150e8ffb37cbb3a184148))
* **sdk.host:** load Data App libraries from jsDelivr and cdnjs only ([2667bc0](https://github.com/holistics/anfra/commit/2667bc0d9f188f74efbf9f28c21ff271ce9dc8c5))
## [0.13.0](https://github.com/holistics/anfra/compare/v0.12.0...v0.13.0) (2026-10-21)

### Features

* **cli:** support uploading duckdb to motherduck during publish ([00e8e4a](https://github.com/holistics/anfra/commit/00e8e4a2a4441dbf1429c07cc0929ed2b3f708df))
## [0.12.0](https://github.com/holistics/anfra/compare/v0.11.1...v0.12.0) (2026-10-21)

### ⚠ BREAKING CHANGES

* **sdk.host:** MountOptions.baseHref is removed and no <base> is
injected: a Data App is one self-contained file.

### Features

* bump anfra-node to 0.9.0 and improve its error handling ([b120367](https://github.com/holistics/anfra/commit/b120367c169bca1db74d0009c4d8e1b635a331f2))
* **cli:** add durable oauth login and credential management ([88adbf1](https://github.com/holistics/anfra/commit/88adbf116edc877a8a1a6162bb6be24daa60f5fd))
* **cli:** add interactive organization picker and auth progress ([bcf5a35](https://github.com/holistics/anfra/commit/bcf5a35efa402448c7921026922917a469d532ad))
* **cli:** align cloud contract and canonical organization urls ([cfd35d6](https://github.com/holistics/anfra/commit/cfd35d6c40a2e2eaa4a49f93f354f118a9a54009))
* **cli:** warn about Data App references a host cannot serve ([04e7f2b](https://github.com/holistics/anfra/commit/04e7f2baedeaa4ccfdee2bbd9eb15ff912122335))
* **cli:** wire auth commands and bearer-authenticated publishing ([a04f0f2](https://github.com/holistics/anfra/commit/a04f0f2463820f9724a35427a30ac5dce8654373))
* formalize background routines ([bcfecd4](https://github.com/holistics/anfra/commit/bcfecd4e1c3e6ba90bf12e6fd27c1cd317fbbca0))
* improve publish cliui ([0c5cc97](https://github.com/holistics/anfra/commit/0c5cc97d068385e082792f1e7a191c9c4bb47c16))
* **sdk.host:** run Data App frames under a content policy ([9654654](https://github.com/holistics/anfra/commit/96546542b82357460fde62d8be4bb530f46c029d))
* **shared:** allow hosts to set error response headers ([2b3efcb](https://github.com/holistics/anfra/commit/2b3efcb77fcc2625db010cb4556434fd7a5bedc8))
* **shared:** check Data App origins and definitions in repoformat ([3976499](https://github.com/holistics/anfra/commit/39764998eb893e62b0419a52b9eff8bac54ad5a7))
* **shared:** expose optional oauth scope requirements in discovery ([804a645](https://github.com/holistics/anfra/commit/804a6457fa4b63ad23ea9ebd5f8449a25978ff67))
* **shared:** name Data Apps in repoformat, for every host ([e53d725](https://github.com/holistics/anfra/commit/e53d725e8200ebcf29152c7e6f4b1f41b9e46c7e))

### Bug Fixes

* **cli:** streamline organization authentication and terminal cleanup ([eb4f148](https://github.com/holistics/anfra/commit/eb4f148dd81dddd7611a1b42e36cf6f7763adab2))
* **sdk.host:** keep a definition's html and head attributes under the policy ([6b2d07d](https://github.com/holistics/anfra/commit/6b2d07d486e432a5e4304ff74a4f4d564e50576d))
* **shared:** read a tag's attributes only when it has some ([5574eea](https://github.com/holistics/anfra/commit/5574eeacaed08556d8f8663eb15f564d4a4c035d))

### Build

* **cli:** validate and embed the optional default cloud url ([13e6cb7](https://github.com/holistics/anfra/commit/13e6cb72ab8ba3fc393e788044a0daaa75bd9a6d))

### Security

* bump brace-expansion and handlebars (W42) ([ea31570](https://github.com/holistics/anfra/commit/ea315706601d2ba8b32b04525a34934e9c4f0932))
* bump tsup to 9 to clear esbuild 0.27.7 (W42) ([9838b7c](https://github.com/holistics/anfra/commit/9838b7ce8fc84ca455ee9b280d7ae0ea557228de))
## [0.11.1](https://github.com/holistics/anfra/compare/v0.11.0...v0.11.1) (2026-10-19)

### ⚠ BREAKING CHANGES

* **engine:** revamp to authorize on typed input
* refactor and introduce executor

### Features

* add query result row cap ([cbfda62](https://github.com/holistics/anfra/commit/cbfda62db26af98485c8606dba0aafb582b0ae4a))
* let host provide the run timeout ([7044896](https://github.com/holistics/anfra/commit/7044896a3e45cd98ec10067e40cb09fcc2404f17))
* pass tenant id to canal-query ([621f23d](https://github.com/holistics/anfra/commit/621f23d50a43205783b21320fbee3860419939a1))
* report compiled AQL for observer ([2682f41](https://github.com/holistics/anfra/commit/2682f411a65581278e4032e9dd72203b29525c59))
* report query run to observers ([e1e2f06](https://github.com/holistics/anfra/commit/e1e2f06d7eb6c62d70b34c21b0e1aedbb885a980))
* stream query result ([8ab3da0](https://github.com/holistics/anfra/commit/8ab3da06a5e406718a9ab824c135e8c0bf3c05cd))
* streaming query ([6c9be5d](https://github.com/holistics/anfra/commit/6c9be5df447846162d81a3a384b4b33f031871a3))

### Bug Fixes

* only show query_failed (422) when error scope is 'User' ([e3f8146](https://github.com/holistics/anfra/commit/e3f814628cde360979efa56cc72e1c7e4f75b70e))
* **sdk.app:** keep Anfra.features as a deprecated view of the installed plugins ([d4760c5](https://github.com/holistics/anfra/commit/d4760c509dc3b04ed8384c588d965cc96d36eaf2))
* **shared:** execute every execution, even when the client left before start ([814e429](https://github.com/holistics/anfra/commit/814e42931ba4009591db73b253b57cd84cd79692))

### Miscellaneous Chores

* **engine:** revamp to authorize on typed input ([10f5e1a](https://github.com/holistics/anfra/commit/10f5e1a3c103b8a9b059c1489c253d4e7c17f5bb))
* refactor and introduce executor ([3f59172](https://github.com/holistics/anfra/commit/3f5917290968463d302816464a85a3aff5438eef))
## [0.11.0](https://github.com/holistics/anfra/compare/v0.10.2...v0.11.0) (2026-10-19)

### ⚠ BREAKING CHANGES

* **sdk:** mountDataApp and serveBridge are replaced by
createHost(...).mount(...), and the Backend option by corePlugin.
Anfra.features is removed: a plugin's API is absent where it is not
installed, so check Anfra.plugins.has(name). The bridge's messages
changed.

### Features

* **appserve:** mount data apps through the plugin host runtime ([269d305](https://github.com/holistics/anfra/commit/269d305e504d6baea0288c3138acbac3432c2545))
* **sdk.host:** carry who started each call, and let a plugin call as its origin ([07813ed](https://github.com/holistics/anfra/commit/07813ed07d9f7977f5d11eb0955c725b7c5b8386))
* **sdk:** add build and testing entrypoints for plugin authors ([11b2e9e](https://github.com/holistics/anfra/commit/11b2e9e68b49905c259fd5af3943692699f6faf2))
* **sdk:** build data app features as plugins on a host runtime ([39caea2](https://github.com/holistics/anfra/commit/39caea2f5b0d47aaedb60d9d13d25b07cf23b574))
* **sdk:** type plugin members from one augmentable registry ([19e848d](https://github.com/holistics/anfra/commit/19e848db064146bf7b2fc51585e171eeb6b36c99))

### Bug Fixes

* **sdk.host:** check what crosses from the frame, and every plugin ([183a773](https://github.com/holistics/anfra/commit/183a773e95798680ee545d46022ce2d953bf98a3))
## [0.10.2](https://github.com/holistics/anfra/compare/v0.10.1...v0.10.2) (2026-10-16)

### Bug Fixes

* bump canal-query to 2.19.1 to avoid duckdb stuck loop ([48c1cd2](https://github.com/holistics/anfra/commit/48c1cd28b11b73b235b3a7e1c3e3caa449ed28c4))
## [0.10.1](https://github.com/holistics/anfra/compare/v0.10.0...v0.10.1) (2026-10-16)

### Features

* disable AQL v2 compiler ([94d1bf2](https://github.com/holistics/anfra/commit/94d1bf265d50843c747aa164e6422c18b2ec66e7))
## [0.10.0](https://github.com/holistics/anfra/compare/v0.9.1...v0.10.0) (2026-10-16)

### Features

* separate envs for sidecars and support serving pprof ([2516521](https://github.com/holistics/anfra/commit/25165215797dd90058f91395ff3decfd69c78813))
* support data source settings ([6ddb716](https://github.com/holistics/anfra/commit/6ddb7168bbeb98577f0db25b90deb1d6e0b1729a))
## [0.9.1](https://github.com/holistics/anfra/compare/v0.9.0...v0.9.1) (2026-10-15)

### Bug Fixes

* fix incorrect anfra-node version ([d3fd713](https://github.com/holistics/anfra/commit/d3fd71327e4f7d4bcfd2a95b56f0ac5c5d73d282))
## [0.9.0](https://github.com/holistics/anfra/compare/v0.8.0...v0.9.0) (2026-10-14)

### Features

* **engine:** add ingest context for lineage and search ([5c6510f](https://github.com/holistics/anfra/commit/5c6510f62db0ee533992f49228933c8074559102))
* **engine:** better types ([fa960a0](https://github.com/holistics/anfra/commit/fa960a0154f2da9d4bca5a4d35592563c8d019f0))
* lineage sdk ([4e3f213](https://github.com/holistics/anfra/commit/4e3f21333aeafd19ab98d9d12767f71348fe9e90))
* minor improvements and refactoring ([d916b32](https://github.com/holistics/anfra/commit/d916b32cb72aad047f27feb06b5b60389533f07c))
* **sdk:** fix copywritings ([58e49a8](https://github.com/holistics/anfra/commit/58e49a89b93b13050bf24cfcdf1db10ad6392fc5))
## [0.8.0](https://github.com/holistics/anfra/compare/anfra-v0.7.1...anfra-v0.8.0) (2026-10-13)

### Features

* **sdk:** export a query's result from a Data App ([5ae069e](https://github.com/holistics/anfra/commit/5ae069e6255658d7a730227fb4d6d8e328757b2f))
## [0.7.2](https://github.com/holistics/anfra/compare/anfra-v0.7.1...anfra-v0.7.2) (2026-10-13)

### Features

* **sdk:** export a query's result from a Data App ([5ae069e](https://github.com/holistics/anfra/commit/5ae069e6255658d7a730227fb4d6d8e328757b2f))
## [0.7.1](https://github.com/holistics/anfra/compare/anfra-v0.7.0...anfra-v0.7.1) (2026-10-12)

### Features

* **appserve:** row actions and a pinned detail pane in the Structure tab ([a6f0cd7](https://github.com/holistics/anfra/commit/a6f0cd703f57b6cd317e4c62be3ab5dbe594ae51))

### Bug Fixes

* **appserve:** scope the Structure tab's styles to its own tree ([5a0e298](https://github.com/holistics/anfra/commit/5a0e298819803cbafdcd1cd716633622f6c8f741))
## [0.7.0](https://github.com/holistics/anfra/compare/anfra-v0.6.1...anfra-v0.7.0) (2026-10-12)

### ⚠ BREAKING CHANGES

* revamp query result data handling
* use json v2 to fix null arrays and avoid similar mistakes

### Features

* add query.export function ([050878d](https://github.com/holistics/anfra/commit/050878de72a168c002056d7879a0683c41530860))
* **cli:** dotted form for CLI object args ([023977f](https://github.com/holistics/anfra/commit/023977fcc571e30f0bf114cf6de7512da767c51d))
* revamp query result data handling ([57a4629](https://github.com/holistics/anfra/commit/57a46294dcb8396c9306a6218f410baa3d9c0e70))

### Bug Fixes

* use json v2 to fix null arrays and avoid similar mistakes ([49d55a8](https://github.com/holistics/anfra/commit/49d55a811db0684f1832f2c762df0c93ef15df3d))
## [0.6.1](https://github.com/holistics/anfra/compare/anfra-v0.6.0...anfra-v0.6.1) (2026-10-12)

## [0.6.0](https://github.com/holistics/anfra/compare/anfra-v0.5.0...anfra-v0.6.0) (2026-10-12)

### Features

* **appserve:** structure tab in the inspect panel ([e580f6e](https://github.com/holistics/anfra/commit/e580f6e83ab8912ffd19e0625ff6abc6f0fe799c))
* **sdk:** read a Data App's structure from its markup, show and locate it ([c2fd61c](https://github.com/holistics/anfra/commit/c2fd61cb08e898e42da21a6478f5cda9c1324ca2))

### Bug Fixes

* **appserve:** pick mode, the toolbar and copying a handle ([8745c5f](https://github.com/holistics/anfra/commit/8745c5fd3e25211d885d375ae4896b2835c06a36))
* **sdk,appserve:** plainer words in the structure's messages ([b056afd](https://github.com/holistics/anfra/commit/b056afde258dfe7b4a7058d4db263be249dd6acb))
* **sdk.app:** declaring an entity or a mapping notifies subscribers ([9e8ccd0](https://github.com/holistics/anfra/commit/9e8ccd074d4245ff65c4623c41e63c7fc1eda1b0))
* **sdk.app:** set the overlay label's parts apart ([333dbff](https://github.com/holistics/anfra/commit/333dbffc2247a75a5bb0b9a99ae8d32ed3baae4c))

### Build

* publish @holistics/anfra-sdk ([df8071d](https://github.com/holistics/anfra/commit/df8071de74815aeed41d32b5966fbd2b5b6b5198))
## [0.5.0](https://github.com/holistics/anfra/compare/anfra-v0.4.3...anfra-v0.5.0) (2026-10-08)

### ⚠ BREAKING CHANGES

* env flags only allow 0 or 1 for affordance. add flag for HIDE_ERROR_CAUSES

### Features

* env flags only allow 0 or 1 for affordance. add flag for HIDE_ERROR_CAUSES ([91933d5](https://github.com/holistics/anfra/commit/91933d55f2954ca50f266d6cc5be8fe27dc4ecf2))
## [0.4.3](https://github.com/holistics/anfra/compare/anfra-v0.4.2...anfra-v0.4.3) (2026-10-08)

### Features

* show update notice for serve, hide for errors ([2ef54ea](https://github.com/holistics/anfra/commit/2ef54eadd64b0916456e25561c14fc934c6bc283))
* show update notice in appserve frontend ([9977f58](https://github.com/holistics/anfra/commit/9977f580f348efcd0d68f0c6cbf64a0ed3a12e56))

### Bug Fixes

* **cli:** update skill plugin name ([610c71e](https://github.com/holistics/anfra/commit/610c71e21b775d4a940c39759c731f3a902e040f))

### Build

* pre-create home folder to prevent others claiming the ownership and permission ([8cd7daa](https://github.com/holistics/anfra/commit/8cd7daa6ad73107c790b274a7142ecffcd76250e))
## [0.4.2](https://github.com/holistics/anfra/compare/anfra-v0.4.1...anfra-v0.4.2) (2026-10-08)

### Bug Fixes

* use tini as the init process to work around sidecar watchdog check ([ec7055a](https://github.com/holistics/anfra/commit/ec7055ad169181078a9d464f19e3a742e2bb8a49))
## [0.4.1](https://github.com/holistics/anfra/compare/anfra-v0.4.0...anfra-v0.4.1) (2026-10-08)

### Build

* release Docker image ([23b819e](https://github.com/holistics/anfra/commit/23b819e61ce9fc7c5950a75e627f87b6612f5aa3))
## [0.4.0](https://github.com/holistics/anfra/compare/anfra-v0.3.0...anfra-v0.4.0) (2026-10-07)

### ⚠ BREAKING CHANGES

* move to apikit, remove socket listener in favor of serve.json
* revamp commands for better typing and affordance

### Features

* add the engine package, this module's public API ([ea3de82](https://github.com/holistics/anfra/commit/ea3de82f844017ab0c5eba183e68c6f5d78ba0cb))
* **appserve:** frontend ([1affde6](https://github.com/holistics/anfra/commit/1affde6b2f6906852ed75622ac61b134f7cafec7))
* **cli:** skills install ([82f9656](https://github.com/holistics/anfra/commit/82f965683b969d1cc304b326ae958e4b55250fd6))
* **engine.query:** support query input (transforms) ([051aeb2](https://github.com/holistics/anfra/commit/051aeb24b8cd1652d49a8b29828fe5e4be86cba1))
* **engine:** add show command ([845e401](https://github.com/holistics/anfra/commit/845e4010b268288673c08cf12e73fa7c06dbac7f))
* **engine:** support querying with SQL ([3bb0732](https://github.com/holistics/anfra/commit/3bb073278bb7f3666abe88db469dded59cad33aa))
* ingest and search ([3401694](https://github.com/holistics/anfra/commit/340169481b142bc0236400067fa2a43d09eca9d9))
* mcp and discovery ([a973b4b](https://github.com/holistics/anfra/commit/a973b4bf548ec79a9c82943b2029da4eed54cca3))
* prepare for anfra cloud ([83d8c7f](https://github.com/holistics/anfra/commit/83d8c7fec08db3001ab4942c7ba321bd50cf9301))
* **sdk:** init anfra SDK ([cb96e0f](https://github.com/holistics/anfra/commit/cb96e0fe2951638f1a917f678d328d74877bd609))
* **shared:** add shared package ([20548be](https://github.com/holistics/anfra/commit/20548be698ee23fa7ebbe0d4d60f86b4dadf0e52))
* telemetry ([a832e27](https://github.com/holistics/anfra/commit/a832e275982883149f67f3bf8a43e65a9635960b))

### Performance Improvements

* batch dataset fetch and retain aml cache in memory ([c13a4b8](https://github.com/holistics/anfra/commit/c13a4b8cd94a0a9fcf9c8ab900f4b7bd6cf61d96))

### Miscellaneous Chores

* move to apikit, remove socket listener in favor of serve.json ([07c20b8](https://github.com/holistics/anfra/commit/07c20b86f332eefbf0b2c0da890b6ac30c8be07c))
* revamp commands for better typing and affordance ([00a2722](https://github.com/holistics/anfra/commit/00a272201116006a19f58c764a37485cb15daf85))

### Security

* bump fast-uri to 3.1.8 and js-yaml to 4.3.2 (W39-2026) ([d107880](https://github.com/holistics/anfra/commit/d107880d97581db376553f8211ad6d5336495f6f))
* **deps:** bump js-yaml to 4.3.1 (ENG-3075) ([e1e6687](https://github.com/holistics/anfra/commit/e1e66876a68d4bf4c64e03f33b3e242437973c0d)), closes [#23](https://github.com/holistics/anfra/issues/23)
* **deps:** bump x/crypto, x/sys, Go toolchain, and npm transitives ([06ea3ff](https://github.com/holistics/anfra/commit/06ea3ff3d10a033192e6c9f1b3e580f3f2f75010))
## [0.3.0](https://github.com/holistics/anfra/compare/anfra-v0.2.0...anfra-v0.3.0) (2026-07-23)

### Build

* bump canal-query 2.13.0 ([63048f3](https://github.com/holistics/anfra/commit/63048f35cdf0021c4fc15677108afc12d0992e82))
* compress download ([25cea57](https://github.com/holistics/anfra/commit/25cea57460cc341ffb5bb8c17305a90322c8507c))
## [0.2.0](https://github.com/holistics/anfra/compare/anfra-v0.1.0...anfra-v0.2.0) (2026-07-22)

### Features

* auto update mechanism ([258a94c](https://github.com/holistics/anfra/commit/258a94cf8ef08dccec2cebbae6f699c9224f43ae))

### Build

* install.sh script ([24de3d9](https://github.com/holistics/anfra/commit/24de3d98b96c23b458284c23a71f3af2038a3d0f))

## [0.1.0](https://github.com/holistics/anfra/compare/c567bd9d4eb4601ca1480de59d02c363ee6f19cc...anfra-v0.1.0) (2026-07-21)

### Features

* implement serve ([1e2fb63](https://github.com/holistics/anfra/commit/1e2fb63b1634ae7052f5ef6b6bfbec2a1deae04a))
* patch aql limit with truncate_rows ([2fd2a90](https://github.com/holistics/anfra/commit/2fd2a90a9075b8732903c72c8c80bef3821dafa4))
* query command ([c567bd9](https://github.com/holistics/anfra/commit/c567bd9d4eb4601ca1480de59d02c363ee6f19cc))
* remove validate --aql, add arg shorthands ([70bf1e2](https://github.com/holistics/anfra/commit/70bf1e29f05153b9ffab7933e4040d9807502e4c))
* validate command ([fa0ce05](https://github.com/holistics/anfra/commit/fa0ce05db16a01b8b853e03cbc63bd3b3f7628d2))

### Bug Fixes

* proper validation for AQL ([d633c21](https://github.com/holistics/anfra/commit/d633c21bbe94a274d7e8e66f71f67c32f368a132))

### Build

* bump anfra_node 0.0.3 ([c9ecb63](https://github.com/holistics/anfra/commit/c9ecb63527ec6b78779afb4fc82c6b7b985b338f))

### Performance Improvements

* enable canal query connection pool when doing serve ([a9a8f25](https://github.com/holistics/anfra/commit/a9a8f250e7a73ce6fb06c98175fc2fd3ea10cb78))
