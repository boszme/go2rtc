package homekit

import (
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/hksv"
	"github.com/AlexxIT/go2rtc/pkg/onvif"
	"github.com/rs/zerolog"
)

const (
	onvifSubscriptionTimeout = 60 * time.Second
	onvifPullTimeout         = 30 * time.Second
	onvifMessageLimit        = 10
	onvifPollDelay           = 750 * time.Millisecond // same as in the Home Assistant
	onvifRenewMargin         = 10 * time.Second
	onvifMinReconnectDelay   = 5 * time.Second
	onvifMaxReconnectDelay   = 60 * time.Second
)

type onvifPullPoint interface {
	PullMessages(timeout time.Duration, limit int) ([]byte, error)
	Renew(timeout time.Duration) error
	Unsubscribe() error
}

type onvifPullPointFactory func(rawURL string, timeout time.Duration) (onvifPullPoint, error)

// onvifMotionWatcher subscribes to ONVIF PullPoint events
// and forwards motion state to an hksv.Server.
type onvifMotionWatcher struct {
	srv      *hksv.Server
	onvifURL string
	holdTime time.Duration
	log      zerolog.Logger

	now                 func() time.Time
	newPullPoint        onvifPullPointFactory
	subscriptionTimeout time.Duration
	pullTimeout         time.Duration
	renewMargin         time.Duration
	messageLimit        int
	pollDelay           time.Duration

	// reconnectDelay grows after each failed connection and resets after a successful one.
	reconnectDelay time.Duration
	// holdTimer clears the motion. It outlives the connection, so the motion
	// will be cleared even if the camera disconnects.
	holdTimer *time.Timer

	subMu sync.Mutex
	sub   onvifPullPoint // active subscription

	done chan struct{}
	once sync.Once
}

func newOnvifMotionWatcher(srv *hksv.Server, onvifURL string, holdTime time.Duration, log zerolog.Logger) *onvifMotionWatcher {
	return &onvifMotionWatcher{
		srv:                 srv,
		onvifURL:            onvifURL,
		holdTime:            holdTime,
		log:                 log,
		now:                 time.Now,
		newPullPoint:        newOnvifPullPoint,
		subscriptionTimeout: onvifSubscriptionTimeout,
		pullTimeout:         onvifPullTimeout,
		renewMargin:         onvifRenewMargin,
		messageLimit:        onvifMessageLimit,
		pollDelay:           onvifPollDelay,
		reconnectDelay:      onvifMinReconnectDelay,
		done:                make(chan struct{}),
	}
}

// startOnvifMotionWatcher creates and starts a new ONVIF motion watcher.
func startOnvifMotionWatcher(srv *hksv.Server, onvifURL string, holdTime time.Duration, log zerolog.Logger) *onvifMotionWatcher {
	w := newOnvifMotionWatcher(srv, onvifURL, holdTime, log)
	go w.run()
	return w
}

// stop shuts down the watcher goroutine and removes the subscription from the camera.
// It doesn't wait for the pending pull request, because it can take up to pullTimeout.
func (w *onvifMotionWatcher) stop() {
	w.once.Do(func() { close(w.done) })
	w.unsubscribe()
}

func (w *onvifMotionWatcher) setSubscription(sub onvifPullPoint) {
	w.subMu.Lock()
	w.sub = sub
	w.subMu.Unlock()
}

// unsubscribe removes the active subscription, it is safe to call it multiple times.
func (w *onvifMotionWatcher) unsubscribe() {
	w.subMu.Lock()
	sub := w.sub
	w.sub = nil
	w.subMu.Unlock()

	if sub == nil {
		return
	}

	w.log.Trace().Msg("[homekit] onvif motion: unsubscribing")
	if err := sub.Unsubscribe(); err != nil {
		w.log.Debug().Err(err).Msg("[homekit] onvif motion: unsubscribe failed")
		return
	}
	w.log.Trace().Msg("[homekit] onvif motion: unsubscribed")
}

// run is the main loop: create subscription, poll, handle events, reconnect on failure.
func (w *onvifMotionWatcher) run() {
	w.log.Debug().Str("url", w.onvifURL).Dur("hold_time", w.holdTime).
		Msg("[homekit] onvif motion watcher starting")

	for {
		select {
		case <-w.done:
			w.log.Debug().Msg("[homekit] onvif motion watcher stopped (before connect)")
			return
		default:
		}

		w.log.Debug().Str("url", w.onvifURL).Msg("[homekit] onvif motion connecting to camera")

		err := w.connectAndPoll()
		if err != nil {
			w.log.Warn().Err(err).Str("url", w.onvifURL).Msg("[homekit] onvif motion error")
		}

		select {
		case <-w.done:
			w.log.Debug().Msg("[homekit] onvif motion watcher stopped (after poll)")
			return
		default:
		}

		delay := w.reconnectDelay
		w.reconnectDelay = min(delay*2, onvifMaxReconnectDelay)

		w.log.Debug().Dur("delay", delay).Msg("[homekit] onvif motion reconnecting")

		select {
		case <-time.After(delay):
		case <-w.done:
			w.log.Debug().Msg("[homekit] onvif motion watcher stopped (during backoff)")
			return
		}
	}
}

// connectAndPoll creates a subscription and polls for events until an error occurs or stop is called.
func (w *onvifMotionWatcher) connectAndPoll() error {
	w.log.Trace().Str("url", w.onvifURL).Dur("timeout", w.subscriptionTimeout).
		Msg("[homekit] onvif motion: creating pull point subscription")

	sub, err := w.newPullPoint(w.onvifURL, w.subscriptionTimeout)
	if err != nil {
		w.log.Debug().Err(err).Str("url", w.onvifURL).
			Msg("[homekit] onvif motion: pull point creation failed")
		return err
	}

	w.log.Info().Str("url", w.onvifURL).Msg("[homekit] onvif motion subscription created")

	w.reconnectDelay = onvifMinReconnectDelay

	w.setSubscription(sub)
	defer w.unsubscribe()

	renewInterval := w.subscriptionRenewInterval()
	renewAt := w.now().Add(renewInterval)

	w.log.Trace().Dur("renew_interval", renewInterval).
		Msg("[homekit] onvif motion: subscription renew scheduled")

	pollCount := 0
	closed := false

	for {
		// Some cameras answer at once, so don't overload them with requests.
		if pollCount > 0 || closed {
			select {
			case <-time.After(w.pollDelay):
			case <-w.done:
			}
		}

		select {
		case <-w.done:
			w.log.Debug().Int("polls", pollCount).
				Msg("[homekit] onvif motion: poll loop stopped")
			return nil
		default:
		}

		if !renewAt.After(w.now()) {
			w.log.Trace().Msg("[homekit] onvif motion: renewing subscription")
			if err := sub.Renew(w.subscriptionTimeout); err != nil {
				w.log.Warn().Err(err).Msg("[homekit] onvif motion: renew failed")
				return err
			}
			renewAt = w.now().Add(renewInterval)
			w.log.Trace().Msg("[homekit] onvif motion: subscription renewed")
		}

		pullTimeout := w.nextPullTimeout(renewAt)

		w.log.Trace().Dur("timeout", pullTimeout).Int("limit", w.messageLimit).
			Int("poll", pollCount+1).Msg("[homekit] onvif motion: pulling messages")

		b, err := sub.PullMessages(pullTimeout, w.messageLimit)
		if errors.Is(err, io.EOF) {
			// Some cameras (ex. Tapo C200 hardware 3.0) close the connection if there are
			// no messages, but the subscription is still active. If it is not, Renew will fail.
			if !closed {
				closed = true
				w.log.Debug().Msg("[homekit] onvif motion: camera closes connection if there are no messages")
			}
			continue
		}
		if err != nil {
			w.log.Debug().Err(err).Int("polls", pollCount).
				Msg("[homekit] onvif motion: pull messages failed")
			return err
		}
		pollCount++

		w.log.Trace().Int("bytes", len(b)).Int("poll", pollCount).
			Msg("[homekit] onvif motion: pull response received")

		if l := w.log.Trace(); l.Enabled() {
			l.Str("body", string(b)).Msg("[homekit] onvif motion: raw response")
		}

		motion, found := onvif.ParseMotionEvents(b)

		w.log.Trace().Bool("found", found).Bool("motion", motion).
			Msg("[homekit] onvif motion: parse result")

		if !found {
			w.log.Trace().Msg("[homekit] onvif motion: no motion events in response")
			continue
		}

		if motion {
			w.motionDetected()
		} else {
			// Camera sent explicit motion=false.
			// Do NOT clear immediately — let the hold timer handle it.
			// This ensures motion stays active for at least holdTime,
			// giving the Home Hub enough time to open the DataStream.
			if w.srv.MotionDetected() {
				w.log.Debug().Msg("[homekit] onvif motion: camera reported clear, waiting for hold timer")
			} else {
				// The start of the motion was not received, probably because it was too short.
				w.log.Debug().Str("body", string(b)).Msg("[homekit] onvif motion: camera reported clear without motion")
			}
		}
	}
}

// motionDetected activates the motion and starts the hold timer, or restarts the timer
// if the motion is already active. This matches the behavior of the built-in MotionDetector.
func (w *onvifMotionWatcher) motionDetected() {
	if w.holdTimer != nil && w.holdTimer.Stop() {
		w.log.Trace().Msg("[homekit] onvif motion: still active, resetting hold timer")
	} else {
		w.srv.SetMotionDetected(true)
		w.log.Debug().Msg("[homekit] onvif motion: detected")
	}

	w.holdTimer = time.AfterFunc(w.holdTime, func() {
		w.srv.SetMotionDetected(false)
		w.log.Debug().Msg("[homekit] onvif motion: hold expired")
	})
}

func (w *onvifMotionWatcher) subscriptionRenewInterval() time.Duration {
	interval := w.subscriptionTimeout - w.renewMargin
	if interval <= 0 {
		interval = w.subscriptionTimeout / 2
	}
	if interval <= 0 {
		interval = time.Second
	}
	return interval
}

func (w *onvifMotionWatcher) nextPullTimeout(renewAt time.Time) time.Duration {
	timeout := w.pullTimeout
	if timeout <= 0 {
		timeout = time.Second
	}

	if untilRenew := renewAt.Sub(w.now()); untilRenew > 0 && untilRenew < timeout {
		timeout = untilRenew
	}

	if timeout <= 0 {
		timeout = time.Second
	}

	return timeout
}

func newOnvifPullPoint(rawURL string, timeout time.Duration) (onvifPullPoint, error) {
	client, err := onvif.NewClient(rawURL)
	if err != nil {
		return nil, err
	}
	return client.CreatePullPointSubscription(timeout)
}

// findOnvifURL looks for an onvif:// URL in stream sources.
func findOnvifURL(sources []string) string {
	for _, src := range sources {
		if strings.HasPrefix(src, "onvif://") || strings.HasPrefix(src, "onvif:") {
			return src
		}
	}
	return ""
}
