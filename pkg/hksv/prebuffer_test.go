package hksv

import (
	"errors"
	"testing"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/pion/rtp"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

var (
	testIFrame = []byte{0, 0, 0, 2, 0x65, 0x11}
	testPFrame = []byte{0, 0, 0, 2, 0x41, 0x22}
)

func newPrebufferConsumer() *HKSVConsumer {
	c := NewHKSVConsumer(testLog)
	c.prebuffer = true
	c.muxer.AddTrack(&core.Codec{Name: core.CodecH264, ClockRate: 90000})
	return c
}

// fillPrebuffer adds 10 fps video with a keyframe every 2 seconds
func fillPrebuffer(c *HKSVConsumer, start time.Time, frames int) {
	for i := 0; i < frames; i++ {
		payload, keyframe := testPFrame, i%20 == 0
		if keyframe {
			payload = testIFrame
		}
		packet := &rtp.Packet{Header: rtp.Header{Timestamp: uint32(i) * 9000}, Payload: payload}
		c.prebufferPacket(0, packet, keyframe, start.Add(time.Duration(i)*100*time.Millisecond))
	}
}

func TestPrebuffer_KeepsDuration(t *testing.T) {
	c := newPrebufferConsumer()
	start := time.Now()

	for frames := 41; frames < 200; frames++ {
		c.prebufferQueue = nil
		fillPrebuffer(c, start, frames)

		first, last := c.prebufferQueue[0], c.prebufferQueue[len(c.prebufferQueue)-1]
		require.True(t, first.keyframe)

		d := last.time.Sub(first.time)
		require.GreaterOrEqual(t, d, prebufferDuration)
		require.Less(t, d, prebufferDuration+2*time.Second) // plus one GOP
	}
}

func TestPrebuffer_StartsFromKeyframe(t *testing.T) {
	c := newPrebufferConsumer()
	c.prebufferPacket(0, &rtp.Packet{Payload: testPFrame}, false, time.Now())
	require.Empty(t, c.prebufferQueue)
}

func TestPrebuffer_LimitWithoutKeyframes(t *testing.T) {
	c := newPrebufferConsumer()
	now := time.Now()
	c.prebufferPacket(0, &rtp.Packet{Payload: testIFrame}, true, now)
	c.prebufferPacket(0, &rtp.Packet{Payload: testPFrame}, false, now.Add(prebufferLimit+time.Second))
	require.Empty(t, c.prebufferQueue)
}

func TestPrebuffer_CopiesPayload(t *testing.T) {
	c := newPrebufferConsumer()
	payload := append([]byte{}, testIFrame...)
	c.prebufferPacket(0, &rtp.Packet{Payload: payload}, true, time.Now())
	payload[5] = 0xFF // depacketizer reuses the buffer
	require.Equal(t, testIFrame, c.prebufferQueue[0].packet.Payload)
}

func TestPrebuffer_DisabledByDefault(t *testing.T) {
	c := NewHKSVConsumer(testLog)
	c.handlePacket(0, &rtp.Packet{Payload: testIFrame}, true)
	require.Empty(t, c.prebufferQueue)
}

func TestPrebuffer_SkipsOutdated(t *testing.T) {
	c := newPrebufferConsumer()
	start := time.Now()
	fillPrebuffer(c, start, 50)
	c.active = true
	c.flushPrebuffer(start.Add(time.Minute))
	require.False(t, c.start)
	require.Empty(t, c.fragBuf)
}

func TestPrebuffer_SentOnActivate(t *testing.T) {
	acc, ctrl := newTestSessionPair(t)
	c := newPrebufferConsumer()
	c.initData = []byte("init")
	close(c.initDone)

	// keyframes at 0, 2, 4 and 6 seconds, last frame at 6.9 seconds
	fillPrebuffer(c, time.Now().Add(-6900*time.Millisecond), 70)
	require.Len(t, c.prebufferQueue, 50) // from 2 seconds

	types := make(chan string, 10)
	go func() {
		for {
			msg, err := ctrl.ReadMessage()
			if err != nil {
				close(types)
				return
			}
			packet := msg.Body["packets"].([]any)[0].(map[string]any)
			types <- packet["metadata"].(map[string]any)["dataType"].(string)
		}
	}()

	require.NoError(t, c.Activate(acc, 1))

	require.Equal(t, "mediaInitialization", <-types)
	require.Equal(t, "mediaFragment", <-types) // 2-4 seconds
	require.Equal(t, "mediaFragment", <-types) // 4-6 seconds

	require.Equal(t, 4, c.seqNum)
	require.NotEmpty(t, c.fragBuf) // 6+ seconds, will be sent with the next keyframe
	require.Empty(t, c.prebufferQueue)
}

func (s *Server) testPrepared() *HKSVConsumer {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.preparedConsumer
}

func newPrebufferServer(t *testing.T, enabled bool) (*Server, *mockStreamProvider, func(value any)) {
	streams := newMockStreamProvider()
	srv, err := NewServer(Config{
		StreamName: "camera", HKSV: true, MotionMode: "api", Prebuffer: enabled,
		Streams: streams, Logger: zerolog.Nop(),
	})
	require.NoError(t, err)

	char := srv.accessory.GetService("204").GetCharacter("B0")
	return srv, streams, func(value any) { srv.SetCharacteristic(nil, 1, char.IID, value) }
}

func TestPrebuffer_FollowsRecordingSetting(t *testing.T) {
	srv, streams, setActive := newPrebufferServer(t, true)
	require.Equal(t, 0, streams.count("camera"))

	setActive(float64(1)) // number from JSON
	setActive(float64(1)) // Home Hub sends it multiple times
	require.Eventually(t, func() bool { return srv.testPrepared() != nil }, time.Second, time.Millisecond)
	time.Sleep(20 * time.Millisecond)
	require.Equal(t, 1, streams.count("camera"))

	// recording takes the consumer, a new one should be ready for the next recording
	first := srv.takePreparedConsumer()
	require.NotNil(t, first)
	require.Eventually(t, func() bool { return srv.testPrepared() != nil }, time.Second, time.Millisecond)
	require.NotSame(t, first, srv.testPrepared())
	require.Equal(t, 2, streams.count("camera"))

	setActive(float64(0))
	require.Nil(t, srv.testPrepared())
	require.Equal(t, 1, streams.count("camera")) // only the recording
}

func TestPrebuffer_StopsAfterUnpair(t *testing.T) {
	srv, streams, setActive := newPrebufferServer(t, true)
	srv.AddPair("id1", []byte("key"), 1)
	setActive(float64(1))
	require.Eventually(t, func() bool { return srv.testPrepared() != nil }, time.Second, time.Millisecond)

	srv.DelPair("id1")
	require.Nil(t, srv.testPrepared())
	require.Equal(t, 0, streams.count("camera"))
}

func TestPrebuffer_ServerDisabled(t *testing.T) {
	srv, streams, setActive := newPrebufferServer(t, false)
	setActive(float64(1))
	time.Sleep(20 * time.Millisecond)
	require.Nil(t, srv.testPrepared())
	require.Equal(t, 0, streams.count("camera"))
}

func TestPrebuffer_StreamError(t *testing.T) {
	srv, streams, setActive := newPrebufferServer(t, true)
	streams.addErr = errors.New("offline")
	setActive(float64(1))
	time.Sleep(20 * time.Millisecond)
	require.Nil(t, srv.testPrepared())
	setActive(float64(0))
}
