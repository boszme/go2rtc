// Author: Sergei "svk" Krashevich <svk@svk.su>
package hksv

import (
	"bytes"
	"errors"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/aac"
	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/AlexxIT/go2rtc/pkg/h264"
	"github.com/AlexxIT/go2rtc/pkg/hap/hds"
	"github.com/AlexxIT/go2rtc/pkg/mp4"
	"github.com/pion/rtp"
	"github.com/rs/zerolog"
)

const (
	// prebufferDuration should be equal to the PrebufferLength in the accessory (char 205)
	prebufferDuration = 4 * time.Second
	// prebufferLimit protects memory if the camera has very rare keyframes
	prebufferLimit = 30 * time.Second
)

type prebufferPacket struct {
	trackID  byte
	packet   *rtp.Packet
	keyframe bool
	time     time.Time
}

// HKSVConsumer implements core.Consumer, generates fMP4 and sends over HDS.
// It can be pre-started without an HDS session, buffering init data until activated.
type HKSVConsumer struct {
	core.Connection
	muxer *mp4.Muxer
	mu    sync.Mutex
	done  chan struct{}
	log   zerolog.Logger

	// Set by Activate() when HDS session is available
	audio    bool
	session  *hds.Session
	streamID int
	seqNum   int
	active   bool
	start    bool // waiting for first keyframe

	// Packets from before the activation, always starts with a keyframe
	prebuffer      bool
	prebufferQueue []prebufferPacket

	// GOP buffer - accumulate moof+mdat pairs, flush on next keyframe
	fragBuf []byte

	// Pre-built init segment (built when tracks connect)
	initData []byte
	initErr  error
	initDone chan struct{} // closed when init is ready
}

// NewHKSVConsumer creates a new HKSV consumer that muxes H264+AAC into fMP4
// and sends fragments over an HDS DataStream session.
func NewHKSVConsumer(log zerolog.Logger) *HKSVConsumer {
	medias := []*core.Media{
		{
			Kind:      core.KindVideo,
			Direction: core.DirectionSendonly,
			Codecs: []*core.Codec{
				{Name: core.CodecH264},
			},
		},
		{
			Kind:      core.KindAudio,
			Direction: core.DirectionSendonly,
			Codecs: []*core.Codec{
				{Name: core.CodecAAC},
			},
		},
	}
	return &HKSVConsumer{
		Connection: core.Connection{
			ID:         core.NewID(),
			FormatName: "hksv",
			Protocol:   "hds",
			Medias:     medias,
		},
		audio:    true,
		muxer:    &mp4.Muxer{},
		done:     make(chan struct{}),
		initDone: make(chan struct{}),
		log:      log,
	}
}

// disableAudio must be called before adding the consumer to a stream.
func (c *HKSVConsumer) disableAudio() {
	c.audio = false
	c.Medias = slices.DeleteFunc(c.Medias, func(media *core.Media) bool {
		return media.Kind == core.KindAudio
	})
}

func (c *HKSVConsumer) AddTrack(media *core.Media, _ *core.Codec, track *core.Receiver) error {
	// Reject late tracks after init segment is built (can't modify fMP4 header)
	select {
	case <-c.initDone:
		c.log.Debug().Str("codec", track.Codec.Name).Msg("[hksv] ignoring late track (init already built)")
		return nil
	default:
	}

	trackID := byte(len(c.Senders))

	c.log.Debug().Str("codec", track.Codec.Name).Uint8("trackID", trackID).Msg("[hksv] AddTrack")

	codec := track.Codec.Clone()
	handler := core.NewSender(media, codec)

	switch track.Codec.Name {
	case core.CodecH264:
		handler.Handler = func(packet *rtp.Packet) {
			c.mu.Lock()
			c.handlePacket(trackID, packet, h264.IsKeyframe(packet.Payload))
			c.mu.Unlock()
		}

		if track.Codec.IsRTP() {
			handler.Handler = h264.RTPDepay(track.Codec, handler.Handler)
		} else {
			handler.Handler = h264.RepairAVCC(track.Codec, handler.Handler)
		}

	case core.CodecAAC:
		handler.Handler = func(packet *rtp.Packet) {
			c.mu.Lock()
			c.handlePacket(trackID, packet, false)
			c.mu.Unlock()
		}

		if track.Codec.IsRTP() {
			handler.Handler = aac.RTPDepay(track.Codec, handler.Handler)
		}

	default:
		return nil // skip unsupported codecs
	}

	c.muxer.AddTrack(codec)
	handler.HandleRTP(track)
	c.Senders = append(c.Senders, handler)

	// Build init segment when all expected tracks are ready
	select {
	case <-c.initDone:
		// already built — ignore late tracks (init is immutable)
	default:
		if len(c.Senders) >= len(c.Medias) {
			c.buildInit()
		}
	}

	return nil
}

// handlePacket adds a packet to the current fragment, or to the prebuffer if the consumer
// is not active yet. Must be called while holding c.mu.
func (c *HKSVConsumer) handlePacket(trackID byte, packet *rtp.Packet, keyframe bool) {
	if !c.active {
		if c.prebuffer {
			c.prebufferPacket(trackID, packet, keyframe, time.Now())
		}
		return
	}

	if !c.start {
		if !keyframe {
			return
		}
		c.start = true
		c.log.Debug().Int("payloadLen", len(packet.Payload)).Msg("[hksv] first keyframe")
	} else if keyframe && len(c.fragBuf) > 0 {
		// New keyframe = flush previous GOP as one mediaFragment
		c.flushFragment()
	}

	b := c.muxer.GetPayload(trackID, packet)
	c.fragBuf = append(c.fragBuf, b...)
}

// prebufferPacket stores a packet and removes old GOPs, so the queue has at least
// prebufferDuration of media. Must be called while holding c.mu.
func (c *HKSVConsumer) prebufferPacket(trackID byte, packet *rtp.Packet, keyframe bool, now time.Time) {
	if !keyframe {
		if len(c.prebufferQueue) == 0 {
			return // wait for the first keyframe
		}
		if now.Sub(c.prebufferQueue[0].time) > prebufferLimit {
			c.prebufferQueue = nil
			return
		}
	}

	// important to copy the payload, because the depacketizer reuses its buffer
	clone := *packet
	clone.Payload = bytes.Clone(packet.Payload)

	c.prebufferQueue = append(c.prebufferQueue, prebufferPacket{trackID, &clone, keyframe, now})

	if !keyframe {
		return
	}

	// new queue starts from the last keyframe which is old enough
	for i := len(c.prebufferQueue) - 1; i > 0; i-- {
		if pkt := &c.prebufferQueue[i]; pkt.keyframe && now.Sub(pkt.time) >= prebufferDuration {
			c.prebufferQueue = slices.Clone(c.prebufferQueue[i:])
			break
		}
	}
}

// flushPrebuffer sends stored packets. Must be called while holding c.mu.
func (c *HKSVConsumer) flushPrebuffer(now time.Time) {
	queue := c.prebufferQueue
	c.prebufferQueue = nil

	// skip outdated packets, for example if the camera is offline
	if len(queue) == 0 || now.Sub(queue[len(queue)-1].time) > prebufferDuration {
		return
	}

	c.log.Debug().Int("packets", len(queue)).Dur("duration", now.Sub(queue[0].time)).Msg("[hksv] flush prebuffer")

	for _, pkt := range queue {
		c.handlePacket(pkt.trackID, pkt.packet, pkt.keyframe)
	}
}

// buildInit creates the init segment from currently connected tracks.
// Must only be called once (closes initDone).
func (c *HKSVConsumer) buildInit() {
	initData, err := c.muxer.GetInit()
	c.initData = initData
	c.initErr = err
	close(c.initDone)
	if err != nil {
		c.log.Error().Err(err).Msg("[hksv] GetInit failed")
	} else {
		c.log.Debug().Int("initSize", len(initData)).Int("tracks", len(c.Senders)).Msg("[hksv] init segment ready")
	}
}

// Activate is called when the HDS session is ready (dataSend.open).
// It sends the pre-built init segment and starts streaming.
func (c *HKSVConsumer) Activate(session *hds.Session, streamID int) error {
	// Wait for init to be ready (should already be done if consumer was pre-started)
	select {
	case <-c.initDone:
	case <-time.After(5 * time.Second):
		// Build init with whatever tracks we have (audio may be missing)
		select {
		case <-c.initDone:
		default:
			if len(c.Senders) > 0 {
				c.log.Warn().Int("tracks", len(c.Senders)).Msg("[hksv] init timeout, building with available tracks")
				c.buildInit()
			} else {
				return errors.New("hksv: no tracks connected after timeout")
			}
		}
	}

	if c.initErr != nil {
		return c.initErr
	}

	c.log.Debug().Int("initSize", len(c.initData)).Msg("[hksv] sending init segment")

	if err := session.SendMediaInit(streamID, c.initData); err != nil {
		return err
	}

	c.log.Debug().Msg("[hksv] init segment sent OK")

	// Enable live streaming (seqNum=2 because init used seqNum=1)
	c.mu.Lock()
	c.session = session
	c.streamID = streamID
	c.seqNum = 2
	c.active = true
	c.flushPrebuffer(time.Now())
	c.mu.Unlock()

	return nil
}

// flushFragment sends the accumulated GOP buffer as a single mediaFragment.
// Must be called while holding c.mu.
func (c *HKSVConsumer) flushFragment() {
	fragment := c.fragBuf
	c.fragBuf = make([]byte, 0, len(fragment))

	c.log.Debug().Int("fragSize", len(fragment)).Int("seq", c.seqNum).Msg("[hksv] flush fragment")

	if err := c.session.SendMediaFragment(c.streamID, fragment, c.seqNum); err == nil {
		c.Send += len(fragment)
	}
	c.seqNum++
}

func (c *HKSVConsumer) WriteTo(io.Writer) (int64, error) {
	<-c.done
	return 0, nil
}

func (c *HKSVConsumer) Stop() error {
	select {
	case <-c.done:
	default:
		close(c.done)
	}
	c.mu.Lock()
	c.active = false
	c.prebuffer = false
	c.prebufferQueue = nil
	c.mu.Unlock()
	return c.Connection.Stop()
}

// Done returns a channel that is closed when the consumer is stopped.
func (c *HKSVConsumer) Done() <-chan struct{} {
	return c.done
}

func (c *HKSVConsumer) String() string {
	return "hksv consumer"
}
