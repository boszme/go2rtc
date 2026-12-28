# Changelog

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
