# go2rtc test app for Home Assistant

Test build of [go2rtc](https://github.com/AlexxIT/go2rtc) with fixes for Tapo cameras and HomeKit Secure Video.
It is not an official go2rtc release. Only for 64-bit ARM (aarch64).

Source code: [tapo-hksv-fixes](https://github.com/boszme/go2rtc/tree/tapo-hksv-fixes)

**Install:** in Home Assistant, add this repository to the app store:

```
https://github.com/boszme/go2rtc#ha-app
```

The app uses `/config/go2rtc_tapo_test.yaml` and can run next to the normal go2rtc, if the ports in this file are different.
