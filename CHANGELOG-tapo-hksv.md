# Tapo C200 + HomeKit Secure Video fixes

Working notes for this branch. Remove this file before opening a pull request.

Based on `dev` (4ab699f7). Tested with a Tapo C200 (firmware 1.3.17), Home Assistant add-on (arm64) and Apple Home.

## Fixed

| # | Change | Tested on real devices | Planned PR |
|---|--------|------------------------|------------|
| 1 | **ONVIF motion events ignored.** The parser only accepted `Name` before `Value`, Tapo sends `Value` first. | Yes | 1, `dev` |
| 2 | **ONVIF subscription lost every minute.** `Renew` was sent to the main port, but the camera only accepts it on the subscription port. Renew failed 63 of 63 times before, worked 7 of 7 after. | Yes | 1, `dev` |
| 3 | **Motion stuck on after a disconnect.** The hold timer was stopped together with the connection. | Yes | 2, `dev` |
| 4 | **Reconnect delay never reset.** It grew up to 60 seconds and stayed there. | Yes, including a camera reboot | 2, `dev` |
| 5 | **HomeKit pairing hangs on wrong PIN.** The server closed the connection without an error response. Sending the error is not enough for an iPhone (tested), the connection must also stay open for the next attempt. | Partly: the iPhone accepts the error and starts the next attempt on the same connection, but its screen stays on "Connecting…" | 3, `master` |
| 6 | **Default PIN changed by accident.** Docs and `master` use `19550224`, `dev` used `27041991`. | No | 4, `dev` |
| 7 | **HKSV never recorded.** Motion sensor linked to the recording service, AAC codec IDs fixed. Reapplies 9f7660b3 by Sergey Krashevich, which was reverted in 602ac9b0 without a reason. | Yes, clips are recorded | 4, `dev` |
| 8 | **Selected recording configuration** is empty until Home Hub sets it, instead of a predefined value. | Yes, together with 7 | 4, `dev` |
| 9 | **ONVIF subscription left on the camera** when go2rtc stops. Now it unsubscribes first (waits 3 seconds at most). Not covered: restart from the web page. | No, only with a simulated camera | 2, `dev` |
| 10 | **Log spam from ONVIF events.** They were written with a separate logger, so go2rtc printed them for everyone with any `log` setting. During motion this was more than half of the log (5493 of 10000 lines). Useful messages are still in the `homekit` log. | No, only with a simulated camera | 2, `dev` |
| 11 | **Slow rediscovery.** go2rtc only answered mDNS queries, so other devices could keep the old pairing status in the cache. Now it announces a changed status, and all cameras at start. | No, only on a test network | 3 or separate, `dev` |
| 13 | **Settings from the Home app were lost after a restart, and Record Audio was ignored.** Now they are saved in the config, and recordings have no audio when Record Audio is off. | No, only with a simulated Home Hub | 4, `dev-1.11.0` |
| 14 | **ONVIF motion with Tapo C200 hardware 3.0 (firmware 1.9.2).** The camera closes the connection if there are no messages. go2rtc made a new subscription every 5 seconds (1937 times in 82 minutes with two cameras) and saw only motion that was active at that moment. Now it keeps the subscription and asks again after 0.75 seconds, same as Home Assistant. Also limits requests to cameras which answer at once. | Yes: no reconnects in 3 hours with two cameras | 1 or 2, `dev-1.11.0` |
| 15 | **Short motion was lost** if it started and ended in the same ONVIF response, because only the last event was used. | No, only tests. Not seen on the C200 yet | separate, `dev-1.11.0` |

## New option

| # | Change | Tested on real devices | Planned PR |
|---|--------|------------------------|------------|
| 12 | **`prebuffer: true`** for HKSV cameras. Recordings include at least 4 seconds before the motion. Off by default, because it needs a permanent connection to the camera (and permanent `ffmpeg` for transcoded sources). Active only while recording is enabled in the Home app. | No, only with a simulated Home Hub and camera | 5, `dev` |

## Docs

- Added `motion: onvif`, `onvif_url` and `motion_hold_time`.
- Replaced the example PIN `12345678`, which is rejected as insecure.
- Separate AAC and OPUS sources for HKSV, because a shared one can add short silences to recordings.

## Open questions

- [ ] About 25% of the camera audio is missing in recordings, so audio runs ahead of video. Not reproduced with a simulated camera.
- [x] Does recording work after a go2rtc restart? Yes. Recording started again about 20 seconds after the restart (calculated from fragment numbers) and went on until the motion ended. Apple Home added it to the clip from before the restart. The next motion made a new clip. Home Hub sends the selected configuration again, but not all settings, see 13.
- [x] Was Record Audio off in the first clips? No. Apple Home turns it on when the camera is paired. go2rtc forgot it after a restart, so it looked disabled in the Home app. See 13.
- [ ] Test 13 with a real Home Hub.
- [ ] C200 hardware 3.0 sometimes reports the end of a motion without the start (21 times in 3.5 hours with two cameras, against 42 detected motions), also with 15. Maybe the camera keeps only the latest state, so motion shorter than the 0.75 seconds between requests is lost. The full response is now in the debug log.
- [ ] The C200 hardware 2.0 closes its event port 12-15 seconds after go2rtc restarts (2 of 2 restarts), although go2rtc unsubscribes on exit. It recovers after 5 seconds. So 9 may not be the reason for the drops.
- [ ] Test `prebuffer` (12) with a real Home Hub: does it accept the stored part, and is the clip time right? go2rtc always told Apple Home that it keeps 4 seconds (`PrebufferLength: 4000`), but stored nothing before.
- [ ] Which part of 7 and 8 is really needed?
- [x] Log of a recording: motion, `DataStream setup`, `dataSend open` and init segment within 0.6 seconds.
- [x] Why does the iPhone stay on "Connecting…" after a wrong PIN (5)? Same on the same iPhone (iOS 27.3.1) with an unpaired Homebridge child bridge, so it is not specific to go2rtc. The error reply is also identical to Home Assistant HomeKit Bridge (HAP-python 6.0.1) and has the same body as Homebridge 2.6.0 (HAP-NodeJS 2.4.0). Most likely iOS behaviour.
- [ ] Test rediscovery (11): remove the camera from Apple Home and add it again.
- [ ] During motion the C200 answers every pull at once, so go2rtc sends about 3 requests per second, each on a new connection. Would a short pause make it easier for the camera?
- [x] Why does audio run ahead of the picture? The C200 loses audio samples itself: 15% of a 29 s raw recording with only one connection, up to 44% in some 2 s parts, together with a few video frames. Its timestamps are right on average, but they are lost on the way to AAC (`aac.RTPDepay` counts frames by itself, the MP4 muxer uses a fixed duration). So the sound was about 3 s early at the end.
- [ ] Workaround to test in a real recording: add `#raw=-af aresample=async=2000:min_hard_comp=0.5` to the `ffmpeg` AAC source. In a replay of the raw recording it kept the claps within 0.6 s of the picture (without it 2.9 s) with 4 inserted silences (47 with `-min_comp 0`). Should it be in the docs, or a default for HKSV?
- [ ] Why does the camera drop ONVIF connections? Two drops happened 1-2 seconds after an abandoned subscription expired (go2rtc restart, test script). Item 9 should prevent the first case. Not certain: with an older build many subscriptions expired without a drop.

## Ideas for later (not part of the planned PRs)

Only standard ONVIF, and only after the current fixes. Ask AlexxIT first if he wants it in go2rtc.

- [ ] **Pass motion events on** from the go2rtc ONVIF server, so other apps don't need their own subscription on the camera.
- [ ] **Pass PTZ commands on** from the go2rtc ONVIF server to the camera. go2rtc has no PTZ now, apps like Frigate talk to the camera directly.
- [ ] **Switches for camera positions in Apple Home** (needs PTZ). The Home app has no pan/tilt controls.

Decided against: the private Tapo API (volume, privacy mode, siren). It can change with any firmware update and would be hard to maintain in go2rtc. Tapo Control is a better place for it.
