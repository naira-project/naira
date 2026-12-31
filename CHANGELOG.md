# Changelog

## [0.1.3-rc](https://github.com/naira-project/naira/compare/v0.1.2...v0.1.3-rc) (2026-12-30)


### Features

* add catalog pgstore migrations ([#247](https://github.com/naira-project/naira/issues/247)) ([53fa491](https://github.com/naira-project/naira/commit/53fa491d75160943b426291ea9bfa627ea3bd6cf))
* **chart:** add openai-api-models catalog plugin ([#383](https://github.com/naira-project/naira/issues/383)) ([7cf524c](https://github.com/naira-project/naira/commit/7cf524c1f8443d1a9a9871e45bd16c23e0554d3e))
* **chart:** link dev tech radar entries to catalog nodes ([#280](https://github.com/naira-project/naira/issues/280)) ([d4fb34c](https://github.com/naira-project/naira/commit/d4fb34c62fa4d4604e3006695061909830741f25))
* **helm:** add Bedrock plugin to Helm chart ([#332](https://github.com/naira-project/naira/issues/332)) ([6258658](https://github.com/naira-project/naira/commit/62586586ee5b12d0db0d692b34170e57c578ad62))
* plugin schema created for catalog graph in docs ([#344](https://github.com/naira-project/naira/issues/344)) ([96578ea](https://github.com/naira-project/naira/commit/96578ea2d324b3be1d11446185bdb535be2ca7cf))
* PostgreSQL-backed catalog and operation store ([#366](https://github.com/naira-project/naira/issues/366)) ([15ee28d](https://github.com/naira-project/naira/commit/15ee28d079921f04bccbde3b8cc7c5bb7fd5a1d5))
* refresh UI data when plugin finished ([#317](https://github.com/naira-project/naira/issues/317)) ([d331af1](https://github.com/naira-project/naira/commit/d331af1a4d360df9503c601a6d51434b145be453))
* switch catalog runtime to PostgreSQL. Upgrade note: a self-managed `catalog-db` Secret now needs a `url` key with the PostgreSQL connection string ([#399](https://github.com/naira-project/naira/issues/399)) ([ed0a9ff](https://github.com/naira-project/naira/commit/ed0a9ffba4a60eadf40ef558ef49984f55088dfa))
* **ui:** add View Logs link for inference endpoints from LiteLLM ([#228](https://github.com/naira-project/naira/issues/228)) ([2e7242a](https://github.com/naira-project/naira/commit/2e7242acf00c4e16a1ec5c2fdb8485c1459870ad))
* **ui:** collapse large groups of related nodes in the catalog graph ([#392](https://github.com/naira-project/naira/issues/392)) ([6e60c00](https://github.com/naira-project/naira/commit/6e60c007d655117ecd9c4d5cac5413892376158b))
* **ui:** overview asset summary cards ([#379](https://github.com/naira-project/naira/issues/379)) ([e6cb271](https://github.com/naira-project/naira/commit/e6cb271fc54b71a399536fc60f967221c65799af))
* **ui:** welcome banner in overview page ([#378](https://github.com/naira-project/naira/issues/378)) ([c4570d7](https://github.com/naira-project/naira/commit/c4570d74e88c8419c4d09d446bc38ef662b39303))


### Bug Fixes

* add uv to mise.toml for the pypi tools ([#281](https://github.com/naira-project/naira/issues/281)) ([69daae9](https://github.com/naira-project/naira/commit/69daae99320fc205b6f6f2b6ca9ece9e8cc11315))
* align operations StartTime definition with EndTime ([#364](https://github.com/naira-project/naira/issues/364)) ([db1e78c](https://github.com/naira-project/naira/commit/db1e78cf9343d7410508bfdc35644f5b3a96885b))
* allow insecure localhost http session cookie ([#278](https://github.com/naira-project/naira/issues/278)) ([b4b117b](https://github.com/naira-project/naira/commit/b4b117b0bb78e2b2ca0982a5e5bb22c7b0a388e1))
* **catalog:** mark interrupted operations ([#412](https://github.com/naira-project/naira/issues/412)) ([3d173ac](https://github.com/naira-project/naira/commit/3d173ac6cd5aa2e89818f143db9d13e6e45d34d3))
* disable plugins with secrets by default ([#372](https://github.com/naira-project/naira/issues/372)) ([953dab5](https://github.com/naira-project/naira/commit/953dab56e7a029b6ebf86f8d4b6508a776143b1e))
* **plugins:** optimize CloudWatch cost ([#350](https://github.com/naira-project/naira/issues/350)) ([22942e9](https://github.com/naira-project/naira/commit/22942e98450ed643ad05e994893f97862722c45b))
* rewrite httpapi tests to use mocks ([#328](https://github.com/naira-project/naira/issues/328)) ([881903e](https://github.com/naira-project/naira/commit/881903e8dcf2ea36fd8b9532192c016752a75808))
* snapshot validation ([#365](https://github.com/naira-project/naira/issues/365)) ([2b88ae9](https://github.com/naira-project/naira/commit/2b88ae9e522e7017f413d8222303ca10a51b3813))
* **ui:** page refresh in left navigation bar with deep links ([#351](https://github.com/naira-project/naira/issues/351)) ([4f0a5a1](https://github.com/naira-project/naira/commit/4f0a5a1fa74b65e59ef9a6ce2d309c2a4cc0f469))
* **ui:** rewrite catalog names and fix padding ([#353](https://github.com/naira-project/naira/issues/353)) ([c3d604f](https://github.com/naira-project/naira/commit/c3d604f72b9cdedcf00cdc4fcb7776da30fcd182))
* **ui:** update icons and sidebar spacing ([#331](https://github.com/naira-project/naira/issues/331)) ([2b6064a](https://github.com/naira-project/naira/commit/2b6064aabc44d50ce1fbccf2be212fcc25f52045))
* **ui:** update UI design ([#382](https://github.com/naira-project/naira/issues/382)) ([7380499](https://github.com/naira-project/naira/commit/7380499f3f1eda817a2237c97595a465650efb8d))

## [0.1.2](https://github.com/naira-project/naira/compare/v0.1.1...v0.1.2) (2026-10-30)


### ⚠ BREAKING CHANGES

* deploy/dev and task platform:deploy, platform:undeploy and forward:all are removed; use `tilt up` / `tilt down`.

### Features

* add Tiltfile dev environment ([#252](https://github.com/naira-project/naira/issues/252)) ([8f9ab44](https://github.com/naira-project/naira/commit/8f9ab44e1e79facad0106b9969c05d26d4933652))
* **chart:** add PostgreSQL subchart with idempotent database seeding ([#262](https://github.com/naira-project/naira/issues/262)) ([b354405](https://github.com/naira-project/naira/commit/b3544059f06a581898dd8e8ffa80337cef981d7c))
* **chart:** langfuse db for test-dependencies ([#292](https://github.com/naira-project/naira/issues/292)) ([b52bf56](https://github.com/naira-project/naira/commit/b52bf56052242d00d2c13ee873c05c2578e19273))
* inference endpoints catalog ([#182](https://github.com/naira-project/naira/issues/182)) ([b668433](https://github.com/naira-project/naira/commit/b668433081ae9dca32fcf37e810da7811cf02048))
* link tech radar entries to catalog models and inference endpoints ([#261](https://github.com/naira-project/naira/issues/261)) ([2b8c35a](https://github.com/naira-project/naira/commit/2b8c35a246e4b2e6ea561062783f78eec5ceb63f))
* list node kinds endpoint ([#273](https://github.com/naira-project/naira/issues/273)) ([5d01bf6](https://github.com/naira-project/naira/commit/5d01bf67ca22f4940535cfc000cdf33be7f7e925))
* openai_api_models plugin ([#219](https://github.com/naira-project/naira/issues/219)) ([2c345c1](https://github.com/naira-project/naira/commit/2c345c1cde6f281165efa63e24c982e2c067866a))
* Remove deploy/dev ([#246](https://github.com/naira-project/naira/issues/246)) ([bf4a725](https://github.com/naira-project/naira/commit/bf4a725e7546675e7f8b9dec32ab2cc71576d2c3))
* two thalamus plugins ([#222](https://github.com/naira-project/naira/issues/222)) ([620eaed](https://github.com/naira-project/naira/commit/620eaedd6fbcc3b63521e605dc9779562f9d1fa0))
* **ui:** add Perses dashboard ([#227](https://github.com/naira-project/naira/issues/227)) ([2966b07](https://github.com/naira-project/naira/commit/2966b076b7c71f6408a26acf982de7f9a4a1d107))
* **ui:** implement icons for portal navbar ([#254](https://github.com/naira-project/naira/issues/254)) ([ddfac79](https://github.com/naira-project/naira/commit/ddfac792f727f3a73a87ccec5c398b48b44c5869))
* **ui:** left navigation bar implementation in OpenMFP portal ([#276](https://github.com/naira-project/naira/issues/276)) ([5421238](https://github.com/naira-project/naira/commit/5421238149fdb61859d9b6a6514cf07c4a5a7ee3))
* **ui:** show node properties per plugin on the detail page ([#305](https://github.com/naira-project/naira/issues/305)) ([7307b43](https://github.com/naira-project/naira/commit/7307b4340bbeb13553870f99a25d1cc986275d70))


### Bug Fixes

* **ci:** let release workflows open PRs with signed commits ([#310](https://github.com/naira-project/naira/issues/310)) ([4913e8e](https://github.com/naira-project/naira/commit/4913e8e723562a53e920562b5ce9ae2b91cf6558))
* **docker:** update and pin base images ([#264](https://github.com/naira-project/naira/issues/264)) ([fa9ab57](https://github.com/naira-project/naira/commit/fa9ab5796cf98c7ed93b287b70b87c7a2a4664a2))
* finalize stable release promotion ([#321](https://github.com/naira-project/naira/issues/321)) ([e48c238](https://github.com/naira-project/naira/commit/e48c23825e948e6603422b6ad4baf11ff475ec60))
* fix broken e2e test ([#258](https://github.com/naira-project/naira/issues/258)) ([cadeb29](https://github.com/naira-project/naira/commit/cadeb290e7d51584834eb3d3acc468d367b05281))
* mise warn ([#265](https://github.com/naira-project/naira/issues/265)) ([339fafd](https://github.com/naira-project/naira/commit/339fafd5f16ea21ea640a6c4b144c2c8151320ce))
* **ui:** expose Prometheus HTTP API authenticated ([#279](https://github.com/naira-project/naira/issues/279)) ([80ca71a](https://github.com/naira-project/naira/commit/80ca71a22030bd2a8c3783447cea72e8e82bcdc9))
* **ui:** make table items clickable ([#250](https://github.com/naira-project/naira/issues/250)) ([99e4fd0](https://github.com/naira-project/naira/commit/99e4fd0201410ad8a4ebe3a652ba529a7e6bcde9))

## [0.1.2-rc](https://github.com/naira-project/naira/compare/v0.1.1...v0.1.2-rc) (2026-10-30)


### ⚠ BREAKING CHANGES

* deploy/dev and task platform:deploy, platform:undeploy and forward:all are removed; use `tilt up` / `tilt down`.

### Features

* add Tiltfile dev environment ([#252](https://github.com/naira-project/naira/issues/252)) ([8f9ab44](https://github.com/naira-project/naira/commit/8f9ab44e1e79facad0106b9969c05d26d4933652))
* **chart:** add PostgreSQL subchart with idempotent database seeding ([#262](https://github.com/naira-project/naira/issues/262)) ([b354405](https://github.com/naira-project/naira/commit/b3544059f06a581898dd8e8ffa80337cef981d7c))
* **chart:** langfuse db for test-dependencies ([#292](https://github.com/naira-project/naira/issues/292)) ([b52bf56](https://github.com/naira-project/naira/commit/b52bf56052242d00d2c13ee873c05c2578e19273))
* inference endpoints catalog ([#182](https://github.com/naira-project/naira/issues/182)) ([b668433](https://github.com/naira-project/naira/commit/b668433081ae9dca32fcf37e810da7811cf02048))
* link tech radar entries to catalog models and inference endpoints ([#261](https://github.com/naira-project/naira/issues/261)) ([2b8c35a](https://github.com/naira-project/naira/commit/2b8c35a246e4b2e6ea561062783f78eec5ceb63f))
* list node kinds endpoint ([#273](https://github.com/naira-project/naira/issues/273)) ([5d01bf6](https://github.com/naira-project/naira/commit/5d01bf67ca22f4940535cfc000cdf33be7f7e925))
* openai_api_models plugin ([#219](https://github.com/naira-project/naira/issues/219)) ([2c345c1](https://github.com/naira-project/naira/commit/2c345c1cde6f281165efa63e24c982e2c067866a))
* Remove deploy/dev ([#246](https://github.com/naira-project/naira/issues/246)) ([bf4a725](https://github.com/naira-project/naira/commit/bf4a725e7546675e7f8b9dec32ab2cc71576d2c3))
* two thalamus plugins ([#222](https://github.com/naira-project/naira/issues/222)) ([620eaed](https://github.com/naira-project/naira/commit/620eaedd6fbcc3b63521e605dc9779562f9d1fa0))
* **ui:** add Perses dashboard ([#227](https://github.com/naira-project/naira/issues/227)) ([2966b07](https://github.com/naira-project/naira/commit/2966b076b7c71f6408a26acf982de7f9a4a1d107))
* **ui:** implement icons for portal navbar ([#254](https://github.com/naira-project/naira/issues/254)) ([ddfac79](https://github.com/naira-project/naira/commit/ddfac792f727f3a73a87ccec5c398b48b44c5869))
* **ui:** left navigation bar implementation in OpenMFP portal ([#276](https://github.com/naira-project/naira/issues/276)) ([5421238](https://github.com/naira-project/naira/commit/5421238149fdb61859d9b6a6514cf07c4a5a7ee3))
* **ui:** show node properties per plugin on the detail page ([#305](https://github.com/naira-project/naira/issues/305)) ([7307b43](https://github.com/naira-project/naira/commit/7307b4340bbeb13553870f99a25d1cc986275d70))


### Bug Fixes

* **ci:** let release workflows open PRs with signed commits ([#310](https://github.com/naira-project/naira/issues/310)) ([4913e8e](https://github.com/naira-project/naira/commit/4913e8e723562a53e920562b5ce9ae2b91cf6558))
* **docker:** update and pin base images ([#264](https://github.com/naira-project/naira/issues/264)) ([fa9ab57](https://github.com/naira-project/naira/commit/fa9ab5796cf98c7ed93b287b70b87c7a2a4664a2))
* fix broken e2e test ([#258](https://github.com/naira-project/naira/issues/258)) ([cadeb29](https://github.com/naira-project/naira/commit/cadeb290e7d51584834eb3d3acc468d367b05281))
* mise warn ([#265](https://github.com/naira-project/naira/issues/265)) ([339fafd](https://github.com/naira-project/naira/commit/339fafd5f16ea21ea640a6c4b144c2c8151320ce))
* **ui:** expose Prometheus HTTP API authenticated ([#279](https://github.com/naira-project/naira/issues/279)) ([80ca71a](https://github.com/naira-project/naira/commit/80ca71a22030bd2a8c3783447cea72e8e82bcdc9))
* **ui:** make table items clickable ([#250](https://github.com/naira-project/naira/issues/250)) ([99e4fd0](https://github.com/naira-project/naira/commit/99e4fd0201410ad8a4ebe3a652ba529a7e6bcde9))

## [0.1.1](https://github.com/naira-project/naira/compare/v0.1.0...v0.1.1) (2026-10-05)


### Features

* add -neo4j graph formatting flag for plugins ([4b5afcb](https://github.com/naira-project/naira/commit/4b5afcb041119ee3738c1bf8d37c7184ec31f6cf))
* add e2e test infra with smoke test ([#154](https://github.com/naira-project/naira/issues/154)) ([304ef27](https://github.com/naira-project/naira/commit/304ef27481b555242a4171b4c63f988ab811b9ed))
* add plugin scheduling and display schedules in UI ([#173](https://github.com/naira-project/naira/issues/173)) ([7228b95](https://github.com/naira-project/naira/commit/7228b958fb550e5061c32315252d7f502b23b525))
* add prometheus, llama.cpp, vllm to dev environment ([#121](https://github.com/naira-project/naira/issues/121)) ([fb83b1b](https://github.com/naira-project/naira/commit/fb83b1b7cdad708ec2764f3d43e2b88765e28a88))
* aligns the operations API with the AIP-151 ([#187](https://github.com/naira-project/naira/issues/187)) ([8de2baa](https://github.com/naira-project/naira/commit/8de2baa82eb2424d606e7c535b2d2b1a483afc99))
* **chart:** naira Helm chart (RFC-009) ([#205](https://github.com/naira-project/naira/issues/205)) ([cd30d0f](https://github.com/naira-project/naira/commit/cd30d0f0e039be57157cda81e977201886601b8e))
* Keycloak integration into Naira ([#95](https://github.com/naira-project/naira/issues/95)) ([9411cd4](https://github.com/naira-project/naira/commit/9411cd4306623ada8d633d5f9a1fed6d2dbe953b))
* linting for go files ([#203](https://github.com/naira-project/naira/issues/203)) ([2c161fc](https://github.com/naira-project/naira/commit/2c161fcec250148ff5ff0fe99b55634c3c898d08))
* mcp plugin & catalog ([#160](https://github.com/naira-project/naira/issues/160)) ([745a3c1](https://github.com/naira-project/naira/commit/745a3c14be97b91364063156a26b7aff9c7c84af))
* migrate the ui-poc from CRA to Vite ([#148](https://github.com/naira-project/naira/issues/148)) ([d3300f6](https://github.com/naira-project/naira/commit/d3300f6dab0cf29c715c0c8c69de88a94ca6792c))
* plugins & ingestion management dialog ([#136](https://github.com/naira-project/naira/issues/136)) ([645c4a2](https://github.com/naira-project/naira/commit/645c4a283c8e60a39ad1e279741358fa43637a0b))
* **plugins:** add GitHub plugin ([#155](https://github.com/naira-project/naira/issues/155)) ([866a6b2](https://github.com/naira-project/naira/commit/866a6b2a4d119ba33bc9434073ca0c6850229c3f))
* refactors plugin execution from synchronous to asynchronous ([#135](https://github.com/naira-project/naira/issues/135)) ([c93e665](https://github.com/naira-project/naira/commit/c93e665ef5988509640fb38bd7746ad0d42c877b))
* support configurable node path prefix per plugin instance ([#125](https://github.com/naira-project/naira/issues/125)) ([738fb33](https://github.com/naira-project/naira/commit/738fb33e6cea513ddd5159870b742636bcf05ad5))
* tech radar implementation ([#175](https://github.com/naira-project/naira/issues/175)) ([ecced24](https://github.com/naira-project/naira/commit/ecced2454dc6109a396ffe2824f72523eca26d22))
* **ui:** kind based page separation ([#152](https://github.com/naira-project/naira/issues/152)) ([fb68112](https://github.com/naira-project/naira/commit/fb681122e99ed71ec6bf27df309bceb13ad60030))
* **ui:** lint UI files with biome ([#167](https://github.com/naira-project/naira/issues/167)) ([01b7a47](https://github.com/naira-project/naira/commit/01b7a4717bda1c6ce1578ffe179bf94b8678c758))
* **ui:** TanStack Table for table solution ([#162](https://github.com/naira-project/naira/issues/162)) ([bdc7e09](https://github.com/naira-project/naira/commit/bdc7e09aaa9da2eb51fb095ba1eb10d454ce035d))


### Bug Fixes

* **chart:** derive render-test image tags from appVersion ([#229](https://github.com/naira-project/naira/issues/229)) ([542e034](https://github.com/naira-project/naira/commit/542e03425297d1a887e08ad3ce707b09eca90306))
* **ci:** create release tag via GitHub API ([#180](https://github.com/naira-project/naira/issues/180)) ([ed9d991](https://github.com/naira-project/naira/commit/ed9d991a2cf6d7c6c7ad7b56d75e6dfc323294a5))
* decode path segments in GetNode ([#144](https://github.com/naira-project/naira/issues/144)) ([db1db64](https://github.com/naira-project/naira/commit/db1db6428f7ef1b22f88e4e9b400086ae22b032d))
* **dev:** declare tech-radar-config volume in the pod's single volumes list ([#197](https://github.com/naira-project/naira/issues/197)) ([d44310f](https://github.com/naira-project/naira/commit/d44310fdf3677dc90806ce12c57190cce87b2963))
* missing cache in plugins Dockerfiles ([#213](https://github.com/naira-project/naira/issues/213)) ([85d48e9](https://github.com/naira-project/naira/commit/85d48e9add8937d0068abb18055f7ae255a79ad6))
* **ui:** improve graph nodes connection ([#172](https://github.com/naira-project/naira/issues/172)) ([09f588c](https://github.com/naira-project/naira/commit/09f588c2fa6ce3d25ae455fba9d215a92b1225a1))
* **ui:** upgrade to Tailwind v4 ([#174](https://github.com/naira-project/naira/issues/174)) ([4a0cba8](https://github.com/naira-project/naira/commit/4a0cba8c17612479b2de9f0c055bb2dc882a13a6))

## [0.1.0](https://github.com/naira-project/naira/compare/v0.0.2...v0.1.0) (2026-07-16)


### Features

* Naira is an open-source AI Engineering Hub that connects existing AI tools into one place to discover, govern and operate AI assets and services and their related components. In this first alpha release, it comes with a set of example PoC plugins for scanning the following Nodes and Relations into the central catalog:
  - Deployments and Services by simple scanning for Service hostnames in Deployments envs
  - FluxCD CRDs and the Deployments they manage
  - LiteLLM models referenced by Deployments
  - models and datasets from MLFlow
  - available datasets in OpenMetadata

*  Naira UI leverages OpenMFP to expose two core views into the asset catalog: a tabular "Catalog Explorer" view for browsing all kinds of assets, and an interactive "Catalog Graph" view for visually exploring the relationships between them, giving users both a structured and a visual lens on their data.
     
([71ed87b](https://github.com/naira-project/naira/commit/71ed87ba4a0d7e14a98fce091f54aefdff70702e))
