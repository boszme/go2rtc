package homekit

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/hksv"
	"github.com/rs/zerolog"
)

func TestOnvifMotionWatcherConnectAndPollRenewsBeforeLeaseExpires(t *testing.T) {
	start := time.Unix(0, 0)
	now := start
	stopErr := errors.New("stop pull loop")

	sub := &fakeOnvifPullPoint{
		t:         t,
		now:       &now,
		pullErrAt: 3,
		pullErr:   stopErr,
	}

	w := newOnvifMotionWatcher(&hksv.Server{}, "onvif://camera", 30*time.Second, zerolog.Nop())
	w.now = func() time.Time { return now }
	w.pollDelay = time.Millisecond
	w.newPullPoint = func(rawURL string, timeout time.Duration) (onvifPullPoint, error) {
		if rawURL != "onvif://camera" {
			t.Fatalf("unexpected ONVIF URL: %s", rawURL)
		}
		if timeout != 60*time.Second {
			t.Fatalf("unexpected subscription timeout: %v", timeout)
		}
		return sub, nil
	}

	err := w.connectAndPoll()
	if !errors.Is(err, stopErr) {
		t.Fatalf("expected %v, got %v", stopErr, err)
	}

	wantPulls := []time.Duration{30 * time.Second, 20 * time.Second, 30 * time.Second}
	if len(sub.pullTimeouts) != len(wantPulls) {
		t.Fatalf("unexpected pull count: got %d want %d", len(sub.pullTimeouts), len(wantPulls))
	}
	for i, want := range wantPulls {
		if sub.pullTimeouts[i] != want {
			t.Fatalf("pull %d timeout mismatch: got %v want %v", i+1, sub.pullTimeouts[i], want)
		}
	}

	if sub.renewCalls != 1 {
		t.Fatalf("expected 1 renew call, got %d", sub.renewCalls)
	}
	if !sub.unsubscribed {
		t.Fatal("expected unsubscribe on exit")
	}
}

func TestOnvifMotionWatcherClearsMotionAfterDisconnect(t *testing.T) {
	srv, err := hksv.NewServer(hksv.Config{StreamName: "camera", HKSV: true, MotionMode: "api"})
	if err != nil {
		t.Fatal(err)
	}

	now := time.Unix(0, 0)
	sub := &fakeOnvifPullPoint{
		t:         t,
		now:       &now,
		response:  onvifMotionResponse,
		pullErrAt: 2,
		pullErr:   io.ErrUnexpectedEOF,
	}

	w := newOnvifMotionWatcher(srv, "onvif://camera", 50*time.Millisecond, zerolog.Nop())
	w.now = func() time.Time { return now }
	w.pollDelay = time.Millisecond
	w.newPullPoint = func(string, time.Duration) (onvifPullPoint, error) { return sub, nil }

	if err = w.connectAndPoll(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected %v, got %v", io.ErrUnexpectedEOF, err)
	}
	if !srv.MotionDetected() {
		t.Fatal("expected active motion right after disconnect")
	}

	time.Sleep(200 * time.Millisecond)

	if srv.MotionDetected() {
		t.Fatal("expected motion to be cleared after hold time")
	}
}

func TestOnvifMotionWatcherResetsReconnectDelay(t *testing.T) {
	now := time.Unix(0, 0)
	sub := &fakeOnvifPullPoint{t: t, now: &now, pullErrAt: 1, pullErr: io.ErrUnexpectedEOF}

	w := newOnvifMotionWatcher(&hksv.Server{}, "onvif://camera", time.Second, zerolog.Nop())
	w.newPullPoint = func(string, time.Duration) (onvifPullPoint, error) { return sub, nil }
	w.reconnectDelay = onvifMaxReconnectDelay

	_ = w.connectAndPoll()

	if w.reconnectDelay != onvifMinReconnectDelay {
		t.Fatalf("unexpected reconnect delay: got %v want %v", w.reconnectDelay, onvifMinReconnectDelay)
	}
}

func TestOnvifMotionWatcherKeepsSubscriptionAfterEOF(t *testing.T) {
	srv, err := hksv.NewServer(hksv.Config{StreamName: "camera", HKSV: true, MotionMode: "api"})
	if err != nil {
		t.Fatal(err)
	}

	stopErr := errors.New("stop pull loop")
	sub := &eofOnvifPullPoint{responses: []any{io.EOF, io.EOF, onvifMotionResponse, io.EOF, stopErr}}

	created := 0
	w := newOnvifMotionWatcher(srv, "onvif://camera", time.Minute, zerolog.Nop())
	w.pollDelay = time.Millisecond
	w.newPullPoint = func(string, time.Duration) (onvifPullPoint, error) {
		created++
		return sub, nil
	}

	if err = w.connectAndPoll(); !errors.Is(err, stopErr) {
		t.Fatalf("expected %v, got %v", stopErr, err)
	}
	if created != 1 {
		t.Fatalf("expected 1 subscription, got %d", created)
	}
	if !srv.MotionDetected() {
		t.Fatal("expected motion from the same subscription")
	}
}

type eofOnvifPullPoint struct {
	responses []any
}

func (e *eofOnvifPullPoint) PullMessages(time.Duration, int) ([]byte, error) {
	res := e.responses[0]
	e.responses = e.responses[1:]
	if err, ok := res.(error); ok {
		return nil, err
	}
	return []byte(res.(string)), nil
}

func (e *eofOnvifPullPoint) Renew(time.Duration) error { return nil }

func (e *eofOnvifPullPoint) Unsubscribe() error { return nil }

const onvifMotionResponse = `<tev:PullMessagesResponse>
<wsnt:NotificationMessage>
<wsnt:Topic>tns1:RuleEngine/CellMotionDetector/Motion</wsnt:Topic>
<wsnt:Message><tt:Message><tt:Data><tt:SimpleItem Name="IsMotion" Value="true"/></tt:Data></tt:Message></wsnt:Message>
</wsnt:NotificationMessage>
</tev:PullMessagesResponse>`

type fakeOnvifPullPoint struct {
	t *testing.T

	now *time.Time

	pullTimeouts []time.Duration
	renewCalls   int
	unsubscribed bool

	response  string
	pullErrAt int
	pullErr   error
}

func (f *fakeOnvifPullPoint) PullMessages(timeout time.Duration, limit int) ([]byte, error) {
	if limit != 10 {
		f.t.Fatalf("unexpected message limit: %d", limit)
	}

	f.pullTimeouts = append(f.pullTimeouts, timeout)
	*f.now = f.now.Add(timeout)

	if f.pullErrAt > 0 && len(f.pullTimeouts) == f.pullErrAt {
		return nil, f.pullErr
	}

	if f.response != "" {
		return []byte(f.response), nil
	}

	return []byte(`<tev:PullMessagesResponse xmlns:tev="http://www.onvif.org/ver10/events/wsdl"/>`), nil
}

func (f *fakeOnvifPullPoint) Renew(timeout time.Duration) error {
	if timeout != 60*time.Second {
		f.t.Fatalf("unexpected renew timeout: %v", timeout)
	}

	f.renewCalls++
	return nil
}

func (f *fakeOnvifPullPoint) Unsubscribe() error {
	f.unsubscribed = true
	return nil
}

func TestOnvifMotionWatcherStopUnsubscribesDuringPull(t *testing.T) {
	sub := &blockingOnvifPullPoint{
		pulling:      make(chan struct{}),
		release:      make(chan struct{}),
		unsubscribed: make(chan struct{}, 10),
	}

	w := newOnvifMotionWatcher(&hksv.Server{}, "onvif://camera", 30*time.Second, zerolog.Nop())
	w.newPullPoint = func(string, time.Duration) (onvifPullPoint, error) { return sub, nil }

	exited := make(chan struct{})
	go func() {
		w.run()
		close(exited)
	}()

	<-sub.pulling
	w.stop() // must not wait for the pending pull

	if n := len(sub.unsubscribed); n != 1 {
		t.Fatalf("expected 1 unsubscribe during the pull, got %d", n)
	}

	close(sub.release)
	<-exited

	if n := len(sub.unsubscribed); n != 1 {
		t.Fatalf("expected no second unsubscribe, got %d", n)
	}
}

type blockingOnvifPullPoint struct {
	pulling, release, unsubscribed chan struct{}
}

func (b *blockingOnvifPullPoint) PullMessages(time.Duration, int) ([]byte, error) {
	close(b.pulling)
	<-b.release
	return nil, io.EOF
}

func (b *blockingOnvifPullPoint) Renew(time.Duration) error { return nil }

func (b *blockingOnvifPullPoint) Unsubscribe() error {
	b.unsubscribed <- struct{}{}
	return nil
}
