# Changelog

## [1.0.1](https://github.com/SaumoPal97/flagferry/compare/v1.0.0...v1.0.1) (2026-11-28)


### Docs

* link the demo video ([737fe1d](https://github.com/SaumoPal97/flagferry/commit/737fe1d76a9bf935c3784fd55acf675ccc89b8eb))

## 1.0.0 (2026-11-28)


### Features

* **cli:** diff, promote, export, import and check commands ([ea93fc6](https://github.com/SaumoPal97/flagferry/commit/ea93fc6058bf99cea897c6985ac80c212ee637f1))
* **demo:** run a real experiment in Staging ([3f51657](https://github.com/SaumoPal97/flagferry/commit/3f516573cc99fc455c99eba7b8b291fb9254a826))
* **demo:** run the experiment in Production, then back-port the winner ([123b918](https://github.com/SaumoPal97/flagferry/commit/123b918c8877f6b0562a973ca12b51e3b3a350ee))
* **demo:** self-hosted Flagsmith stack with drifted demo data ([bc21d01](https://github.com/SaumoPal97/flagferry/commit/bc21d0177c26496a134bea00c128810838577827))
* **diff:** name-based flag model and diff engine ([085a4d3](https://github.com/SaumoPal97/flagferry/commit/085a4d31ea926dbca4dc422a4c9d28a6da7fe777))
* **flagsmith:** Admin API client for projects, segments and flags ([0e9e217](https://github.com/SaumoPal97/flagferry/commit/0e9e217b3579d0babe3d13abbedfb59467db0c50))
* **flagsmith:** list an environment's experiments ([a9fbdd4](https://github.com/SaumoPal97/flagferry/commit/a9fbdd49e9398d43759fb3000ab14e42ed1e43ee))
* hold back a flag in an experiment instead of failing the release ([2abc7d7](https://github.com/SaumoPal97/flagferry/commit/2abc7d718e09f2dc644db2504f08b99156dcc04f))
* **manifest:** Git-friendly YAML export/import format ([8d92b07](https://github.com/SaumoPal97/flagferry/commit/8d92b071be1efd9296db1f1c53e7281ab78cc112))
* mark flags that are in an experiment ([c678c7f](https://github.com/SaumoPal97/flagferry/commit/c678c7f6f21d0b46bc51084e620054bb3504c161))
* **promote:** leave a flag alone while an experiment runs on it ([3c534ec](https://github.com/SaumoPal97/flagferry/commit/3c534ecd7ce67975770d2539d6681cd104f27031))
* **promote:** plan, apply and verify flag promotions ([a361540](https://github.com/SaumoPal97/flagferry/commit/a361540ef611b979720eb46114f78040f0839075))
* **tui:** edit a flag's value in an environment with e ([aa2363a](https://github.com/SaumoPal97/flagferry/commit/aa2363a74184f68916e868fd18c92b74357d907d))
* **tui:** interactive grid with live diff and guarded promotion ([b23e6a7](https://github.com/SaumoPal97/flagferry/commit/b23e6a7311a1f9edcb35cec01d8921f95a59e91b))
* **tui:** turn a flag on or off in an environment with t ([f640852](https://github.com/SaumoPal97/flagferry/commit/f640852c734d8f22e1a32c1de8a77d8de8790b0f))
* **workspace:** load a project's flags across environments ([9e07143](https://github.com/SaumoPal97/flagferry/commit/9e07143741cbfd16332e2d07f3a8c5faf7c4c1e5))


### Bug Fixes

* **cli:** never show FLAGSMITH_API_KEY in --help output ([9d6ca69](https://github.com/SaumoPal97/flagferry/commit/9d6ca69a291bde74a201ef2bc76979046d45ee84))
* correct verb agreement in drift summaries ("1 of 9 flags differs") ([a765542](https://github.com/SaumoPal97/flagferry/commit/a765542f720169860cee474ac2ae5d701fa80f3e))
* **demo:** run the seed as root so it can write demo/out on Linux hosts ([3e154b0](https://github.com/SaumoPal97/flagferry/commit/3e154b00c3787534700f7f22413ab4c91fec69d6))


### CI

* align the workflow with Flagsmith's Go repositories ([bdccfdc](https://github.com/SaumoPal97/flagferry/commit/bdccfdc68690929fa01f5e8308b0b8a9f3e329cf))
* release with release-please and GoReleaser, as flagsmith-cli does ([f3083c5](https://github.com/SaumoPal97/flagferry/commit/f3083c5b98de18b4b2f1ba9f65506e87f2548312))
* unit tests plus e2e against real Flagsmith; drift-check example ([0cd6304](https://github.com/SaumoPal97/flagferry/commit/0cd6304ef7425cf123ca15aab28fe63e68700034))


### Docs

* contributing guide, security policy, code of conduct and GitHub templates ([e1be21a](https://github.com/SaumoPal97/flagferry/commit/e1be21aee12982b8eaea8f7075c99b663a244b69))
* describe toggling and editing flags in the interactive view ([e6d5528](https://github.com/SaumoPal97/flagferry/commit/e6d5528251e73fba47bed0d49d29c07226df507b))
* experiments, and the Flagsmith issues flagferry addresses ([4ec7e4e](https://github.com/SaumoPal97/flagferry/commit/4ec7e4e560c240c7ccb9f4c8c461ea6bacf59512))
* logo, the Production experiment story, and more related issues ([7136192](https://github.com/SaumoPal97/flagferry/commit/71361923cc54fa55aa8a9493a6a9e580af5a5faf))
* README with quick start, how it works and Flagsmith usage; demo script ([771ac35](https://github.com/SaumoPal97/flagferry/commit/771ac35e2732f68e23e952eeda626147f58f116c))


### Refactoring

* **promote:** move undo backups into the promote package ([bb4c771](https://github.com/SaumoPal97/flagferry/commit/bb4c771a05cbcf8177b1176d7fb83ec97fdbcb27))


### Tests

* end-to-end script against the self-hosted demo stack ([21fcf92](https://github.com/SaumoPal97/flagferry/commit/21fcf92bcd3aaad378f1839e4e8f068c4b815490))
* in-memory Flagsmith for tests; cover the CLI, interactive view and client retries ([0d4b215](https://github.com/SaumoPal97/flagferry/commit/0d4b215fc0bbf64aff379c090143e30a22835ebe))


### Other

* lint with golangci-lint using Flagsmith's Go linter set ([202d522](https://github.com/SaumoPal97/flagferry/commit/202d522bda60bfb1eebce43d8e712c9a9cb24804))
* pre-commit hooks and make targets for lint, coverage and hooks ([3557384](https://github.com/SaumoPal97/flagferry/commit/3557384c5147e770cd5105da80f6beb3b3f88f53))
* Renovate for security updates, as in Flagsmith's repositories ([9772786](https://github.com/SaumoPal97/flagferry/commit/97727860dbb99719266d752d5ec7e80ad5850aa8))
* scaffold flagferry repo with build plan ([f367a38](https://github.com/SaumoPal97/flagferry/commit/f367a38de46c086d60ec7c160984e2c2b573ca6c))
