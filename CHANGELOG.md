# Changelog

## [0.3.0](https://github.com/fredrikaverpil/agyline/compare/v0.2.0...v0.3.0) (2026-12-30)


### Features

* add optional current branch PR indicator on line 2 ([#8](https://github.com/fredrikaverpil/agyline/issues/8)) ([d393af1](https://github.com/fredrikaverpil/agyline/commit/d393af15db1ac769989c58780eb904dc5354a635))


### Bug Fixes

* **debug:** write stdin.json atomically and avoid debug.log truncation race ([#11](https://github.com/fredrikaverpil/agyline/issues/11)) ([8ff4824](https://github.com/fredrikaverpil/agyline/commit/8ff482458db23b28e8be8cf5dcc2eb43b6edade0))
* **pr:** treat zero StartedAt as missing in isNewerCheck ([#14](https://github.com/fredrikaverpil/agyline/issues/14)) ([178bff0](https://github.com/fredrikaverpil/agyline/commit/178bff011f5491ebc8b70907a549a6d074fd750a))


### Performance Improvements

* deduplicate status and update refreshes with cachelock ([#12](https://github.com/fredrikaverpil/agyline/issues/12)) ([7a0ff52](https://github.com/fredrikaverpil/agyline/commit/7a0ff52f24a8dfee265fe71020211c2871c5f5d3))
* **git:** skip git lookup when vcs.type is not git ([#16](https://github.com/fredrikaverpil/agyline/issues/16)) ([e9691da](https://github.com/fredrikaverpil/agyline/commit/e9691da2521732bba704e0c9170eb59bee320065))

## [0.2.0](https://github.com/fredrikaverpil/agyline/compare/v0.1.0...v0.2.0) (2026-12-30)


### Features

* add cold prompt cache indicator ([#6](https://github.com/fredrikaverpil/agyline/issues/6)) ([596fd2e](https://github.com/fredrikaverpil/agyline/commit/596fd2eaf47df9239051a1720c07a6695f0d3a27))


### Bug Fixes

* show full-window context percentage and derive compact warning ([#4](https://github.com/fredrikaverpil/agyline/issues/4)) ([7a1553b](https://github.com/fredrikaverpil/agyline/commit/7a1553bde1d145771a5be954d0189dc833d36371))

## 0.1.0 (2026-12-29)


### Features

* add ANSI status line renderer and CLI entrypoint ([a3d88cc](https://github.com/fredrikaverpil/agyline/commit/a3d88cc8a9b4f54d8f9106c8a9ec53937c951437))
* add core paths, jsonfile, git, and update packages ([3bc7d35](https://github.com/fredrikaverpil/agyline/commit/3bc7d354327f59ba7b61b253665b6591a1be090f))
* **capture:** add testdata capture script ([7eeef12](https://github.com/fredrikaverpil/agyline/commit/7eeef12ad02f7efd0e703163bd99f56631f47733))
* **render:** add optional -title conversation title flag ([33cc7a1](https://github.com/fredrikaverpil/agyline/commit/33cc7a1b312072599451fce944adbe2555da5a9e))
* **render:** show active cycle_mode on a second line ([275e1f1](https://github.com/fredrikaverpil/agyline/commit/275e1f199002378e161056ee1f647a905dfdc92a))
* **status:** add plan-aware Google Service Health client ([255487d](https://github.com/fredrikaverpil/agyline/commit/255487df80cd1471840532f73e37554921ec2b96))
* **stdin:** parse agy statusLine payload with schema tests ([d291a58](https://github.com/fredrikaverpil/agyline/commit/d291a5806b4d66083067a130a64d6ddcb779fec9))


### Miscellaneous Chores

* release 0.1.0 ([c6129b2](https://github.com/fredrikaverpil/agyline/commit/c6129b27f2ae96d89f47758857d01bffd25745c3))
