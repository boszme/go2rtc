# Changelog

## 0.0.10

Built from `d645d3d8` (branch `tapo-hksv-debug`).

- New option `prebuffer: true` for HomeKit cameras: recordings include at least 4 seconds before the motion. Off by default, because go2rtc then stays connected to the camera all the time
- HomeKit: go2rtc tells the network when a camera is paired or removed, so Apple Home should find it again faster
- ONVIF: internal messages no longer fill the log
- HomeKit: pairing data is sent in the original order again, the 0.0.9 test made no difference

## 0.0.9

Built from `4e58e2b8` (branch `tapo-hksv-debug`).

- HomeKit test: pairing data is sent in the same order as Scrypted and Homebridge, to see if the iPhone then shows an error for a wrong PIN
- ONVIF: go2rtc removes its motion subscription from the camera when the app stops

## 0.0.8

Built from `c2d2e82f` (branch `tapo-hksv-debug`).

- Debug logs for every HomeKit pairing step, to find out why a wrong PIN still hangs on the iPhone

## 0.0.7

Built from `c03def41`.

- HomeKit: a wrong PIN should show an error on the iPhone, and you can try again
- HomeKit: default PIN is `195-50-224` again, only for new pairings

## 0.0.6

- HomeKit Secure Video: recording works
- ONVIF: motion events and subscription renewals work with Tapo C200
- ONVIF: motion clears and reconnects work after the camera disconnects
