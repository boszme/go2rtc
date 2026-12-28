# go2rtc (HKSV)

A replacement for the official go2rtc app. It uses the same ports and the same config file, `/config/go2rtc.yaml`.

**Only one of them can run at a time.**

## Switch from the official app

You don't need to change your config. Streams, HomeKit pairings and other settings keep working.

1. Make a backup of `/config/go2rtc.yaml`.
2. Install this app, but don't start it yet.
3. Stop the official app and turn off its **Start on boot**.
4. Start this app and turn on its **Start on boot**.

Apps and integrations that use go2rtc by its address and port don't need any changes.

**If a camera is already in Apple Home** and you add `hksv: true` to it, remove the camera from Apple Home and add it again. Otherwise the recording options may not appear.

## Switch back

Stop this app and start the official one. You can keep the same config, the official app ignores the new options (`hksv`, `motion`, `onvif_url`, `prebuffer`, `settings`). Cameras stay in Apple Home, but only with live view.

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
