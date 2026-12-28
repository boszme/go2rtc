# go2rtc with HomeKit Secure Video

[go2rtc](https://github.com/AlexxIT/go2rtc) by Alexey Khit as a Home Assistant app, with fixes and features that are not in the official release yet:

- HomeKit Secure Video recording, based on the development version of go2rtc
- motion events from Tapo and other ONVIF cameras
- `prebuffer` option: recordings include the seconds before the motion

This is an unofficial build. Please don't report its problems to the go2rtc project. The plan is to send the changes there, and to close this repository when they are merged.

## Install

In Home Assistant, add this repository to the app store:

```
https://github.com/boszme/go2rtc
```

The app replaces the official go2rtc app, see [DOCS.md](go2rtc_hksv/DOCS.md).

## Branches

| Branch | Content |
|---|---|
| [`tapo-hksv`](https://github.com/boszme/go2rtc/tree/tapo-hksv) | this Home Assistant app |
| [`tapo-hksv-1.11`](https://github.com/boszme/go2rtc/tree/tapo-hksv-1.11) | go2rtc source code with our changes |
| `master` and others | copies from the go2rtc project |

## Updates

Every day [a workflow](.github/workflows/update.yml) merges the latest go2rtc `master` with our changes, runs all unit tests and publishes a new version if something changed. If the merge or a test fails, nothing is published.

The binaries are built by GitHub. Every release has the exact source code attached.
