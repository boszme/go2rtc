# go2rtc (HKSV)

A replacement for the official go2rtc app. It uses the same ports and the same config file, `/config/go2rtc.yaml`.

**Only one of them can run at a time.** Stop the official app and turn off its "Start on boot" before you start this one.

To go back, stop this app and start the official one again.

## HomeKit Secure Video with a Tapo camera

```yaml
streams:
  camera1:
    - rtsp://user:password@192.168.1.123:554/stream1
    - ffmpeg:camera1#audio=aac#raw=-af aresample=async=2000:min_hard_comp=0.5  # for recordings
    - ffmpeg:camera1#audio=opus  # for live view

homekit:
  camera1:
    name: Camera 1
    hksv: true
    motion: onvif
    onvif_url: onvif://user:password@192.168.1.123:2020
    prebuffer: true  # optional, keeps the camera connected all the time
```

Turn on motion detection in the Tapo app. Then add the camera in Apple Home with the PIN `195-50-224` and select **Stream and Record**.

All options are described in the [HomeKit documentation](https://github.com/boszme/go2rtc/blob/tapo-hksv-1.11/internal/homekit/README.md).
