# Changelog

## [1.0.1](https://github.com/secondshift-labs/orca-bots/compare/v1.0.0...v1.0.1) (2026-12-12)


### Bug Fixes

* **lock:** write the lock whole before it takes its name ([cdaf453](https://github.com/secondshift-labs/orca-bots/commit/cdaf4531e817725f8ca425ca250d25ff94c6a7f20e7503fd95caf442cd3fd87f))
* **update:** bring the plugin and bots up after mise or brew upgrades ([bd0dad0](https://github.com/secondshift-labs/orca-bots/commit/bd0dad0db48e97e90e5bb33d98b62d98aaaae702f67d125e796dd57bd4fbef40))
* **update:** check every folder above mise up to the root ([ad28a70](https://github.com/secondshift-labs/orca-bots/commit/ad28a70d0f3ea0148da5db9aedc48fb61e7a3526f68f3735b58337c1ada219cd))
* **update:** guess where two configs ask for the copy that runs ([3d70027](https://github.com/secondshift-labs/orca-bots/commit/3d7002764343c6c27f195c1ebec637edb9a603516992e7b95a6abc0b63c2e0b0))
* **update:** keep the path's refusal below another tool's marker ([41d543d](https://github.com/secondshift-labs/orca-bots/commit/41d543dea5fdcdc99ac5cfcddb67cc4dbebf8a222074c7d54e538b81045b2352))
* **update:** know a marker only by a kind of backend that mise has ([99acdd2](https://github.com/secondshift-labs/orca-bots/commit/99acdd2c22da046a46d243d76e054ac7d375b36c91f4ff670075135c40a36b6e))
* **update:** let only a marker that identifies a tool name another ([3ad12f2](https://github.com/secondshift-labs/orca-bots/commit/3ad12f2088fa0901d1bc027bffc0a2b5d60e6a0460076f2d4b461a0510605424))
* **update:** name the mise or brew command in the release notice ([4602092](https://github.com/secondshift-labs/orca-bots/commit/4602092564bb60b37c309325b86d484c4e1f52944d8c0e0d69ea68c2cf72d411))
* **update:** read a mise marker without following a link ([7e31578](https://github.com/secondshift-labs/orca-bots/commit/7e315787b8a627c3723e4ef672bbbfdb4de01ab6d6f7dd58e635230859791991))
* **update:** read every mise ls entry before saying no config asks ([f17d677](https://github.com/secondshift-labs/orca-bots/commit/f17d67756e3507e9aa08e8278406a48051c1adf67de4e8d26dc510ce6770de53))
* **update:** read only a marker that the binary's owner owns ([bc2bb46](https://github.com/secondshift-labs/orca-bots/commit/bc2bb4630d48e108dbe690af95bfe23cd3dfd19a70868599eec6210d278c5a59))
* **update:** run the mise that was checked, and finish a held release ([3dd5adf](https://github.com/secondshift-labs/orca-bots/commit/3dd5adfb0f73e92cccbcdad70189448e38c912ee1f356c29ae6aafd6529b0b2d))
* **update:** take mise's answer only where it names the config ([231298b](https://github.com/secondshift-labs/orca-bots/commit/231298b6f18d3804e72c07a4de6103171108a43bb85d16c0b66d1240a52c4856))
* **update:** trust only a mise and a marker that others cannot change ([23ce723](https://github.com/secondshift-labs/orca-bots/commit/23ce723029b35e6dd3e324ed4c9971453e4e12220855f1b458b41fe1aa428026))

## 1.0.0 (2026-12-11)


### Features

* add the bot engine and the gadfly review bot ([d7c5c33](https://github.com/secondshift-labs/orca-bots/commit/d7c5c3314793b072c4140d4ce6f55b9ef04c9b516b4e6026d431d30ea6edb77b))
* add the orca-bots command, its skills and the plugin ([0b57a1d](https://github.com/secondshift-labs/orca-bots/commit/0b57a1dbdebc58564ce4f4f4ec9ae9d9e29bf880d2633b220aa45062dec8d582))
* add the self-update and the plugin install ([f9f51f6](https://github.com/secondshift-labs/orca-bots/commit/f9f51f6a54af8c4326b43b969b9133f67485972c30725083f5ab8d5ad52c00a4))


### Bug Fixes

* **bot:** count a precheck's time from its start ([b64527f](https://github.com/secondshift-labs/orca-bots/commit/b64527ff250d097383a68003c396b01e57870ce428c87b71d072a41c72fda57d))
* **bot:** give a precheck Orca's limit on its own command line ([ecb6704](https://github.com/secondshift-labs/orca-bots/commit/ecb6704f439ad52eb9802cdb3facadd8ace52771fce1f2cd89d967b12ddc10c0))
* **bot:** keep the precheck path of the settings file ([6b032a4](https://github.com/secondshift-labs/orca-bots/commit/6b032a4bf604de7dfcd22d81a621fd7c9f7c8c6594535f7dddbdc389a8c4dbf3))
* **bot:** refuse a bot id that names a command, and the kind bot ([187a6e2](https://github.com/secondshift-labs/orca-bots/commit/187a6e2e496fe16bd01500e0647110849ae340de2cb497dfdf03a7e363ed8ba2))
* **gadfly-review:** ask a gadfly that was not found again ([5ea353b](https://github.com/secondshift-labs/orca-bots/commit/5ea353bad238fffa34a3d9e48f8d999121b8c0e5bbcbeb62cf63deeb7e483f99))
* **gadfly-review:** copy the owner's settings from an unreadable record ([29ce182](https://github.com/secondshift-labs/orca-bots/commit/29ce182eb1c7cc2ade5be5562698d7d258a54f975c5bcb3c5bd87928c8d5ae7d))
* **gadfly-review:** find a gadfly that is not on PATH before a takeover ([0a83297](https://github.com/secondshift-labs/orca-bots/commit/0a8329793438b42217a46c14dc520c9f96fa4781eb78d14c00af300c422b15a8))
* **gadfly-review:** finish a takeover only once the settings are copied ([81eb1d0](https://github.com/secondshift-labs/orca-bots/commit/81eb1d047732e7bb13da80794f21a9a269f1b5942bd711517d98181291b37c8c))
* **gadfly-review:** go on only for gadfly's exact unknown-command answer ([c9f572e](https://github.com/secondshift-labs/orca-bots/commit/c9f572e17dc9a309d5dd8871c962c044e9edcaf49289fd774d8c47a74318a270))
* **gadfly-review:** name the real failure of gadfly's settings ([9de51db](https://github.com/secondshift-labs/orca-bots/commit/9de51db6f5d45e3b3b6736adc73ce2f6bbd48f0f34b8fc4a9ee0736332744ea0))
* **gadfly-review:** read gadfly's record before the takeover ([8ac052c](https://github.com/secondshift-labs/orca-bots/commit/8ac052c737e85d08db1333121c9e2b02bcd8c42f8a3b5ad80315fa841db5c015))
* **gadfly-review:** say what each refusal means, and record unread bots ([f358b97](https://github.com/secondshift-labs/orca-bots/commit/f358b975baf75965e5d52c1b1589d6e65d239f3dc7bbfe8aa7bd5ca50dc76133))
* **gadfly-review:** take the bot over only once gadfly lets it go ([2930cd7](https://github.com/secondshift-labs/orca-bots/commit/2930cd79386c31bff30afa6ed8df574de691b84ea1d354d1639e1b776347d7ea))
* **proc:** say the time that a child had when the caller's deadline ends it ([3ffd72f](https://github.com/secondshift-labs/orca-bots/commit/3ffd72f054e9ced390ce4e9e0276b8c75b03a2c3bde4dae4ab6a7bc6238afe4b))
* **update:** warn and go on when a bot's defaults cannot be read ([a3fd165](https://github.com/secondshift-labs/orca-bots/commit/a3fd165f952820494c4c582f855483cae7b8d25e732914095061610942e2b6cc))
