package hksv

import (
	"sync"
	"testing"
	"time"

	"github.com/AlexxIT/go2rtc/pkg/core"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

type mockSettingsStore struct {
	mu    sync.Mutex
	saves []map[string]int
}

func (m *mockSettingsStore) SaveSettings(_ string, settings map[string]int) error {
	m.mu.Lock()
	m.saves = append(m.saves, settings)
	m.mu.Unlock()
	return nil
}

func newSettingsServer(t *testing.T, cfg Config) (*Server, *mockSettingsStore) {
	store := &mockSettingsStore{}
	cfg.StreamName = "camera"
	cfg.HKSV = true
	cfg.MotionMode = "api"
	cfg.SettingsStore = store
	cfg.Logger = zerolog.Nop()
	if cfg.Streams == nil {
		cfg.Streams = newMockStreamProvider()
	}
	srv, err := NewServer(cfg)
	require.NoError(t, err)
	return srv, store
}

func (s *Server) testSet(name string, value any) {
	s.SetCharacteristic(nil, 1, s.settingChar(name).IID, value)
}

func hasAudio(c *HKSVConsumer) bool {
	for _, media := range c.Medias {
		if media.Kind == core.KindAudio {
			return true
		}
	}
	return false
}

func TestSettings_SurviveRestart(t *testing.T) {
	srv, store := newSettingsServer(t, Config{})
	srv.AddPair("id1", []byte("key"), 1)

	srv.testSet(settingRecording, float64(1))
	srv.testSet(settingRecordingAudio, float64(1))
	srv.testSet(settingRecordingAudio, float64(1)) // Home Hub sends it multiple times
	srv.testSet(settingEventSnapshots, false)
	require.Len(t, store.saves, 3)

	saved := store.saves[2]
	require.Equal(t, map[string]int{"recording": 1, "recording_audio": 1, "event_snapshots": 0}, saved)

	srv, _ = newSettingsServer(t, Config{Pairings: srv.pairings, Settings: saved})
	require.Equal(t, 1, srv.settingChar(settingRecording).Value)
	require.Equal(t, 1, srv.settingChar(settingRecordingAudio).Value)
	require.Equal(t, false, srv.settingChar(settingEventSnapshots).Value)
	require.Equal(t, true, srv.settingChar(settingCameraActive).Value)
}

func TestSettings_RecordingAudio(t *testing.T) {
	srv, _ := newSettingsServer(t, Config{})
	require.False(t, hasAudio(srv.newConsumer()))

	srv.testSet(settingRecordingAudio, float64(1))
	require.True(t, hasAudio(srv.newConsumer()))

	srv.testSet(settingRecordingAudio, float64(0))
	require.False(t, hasAudio(srv.newConsumer()))
}

func TestSettings_AudioForOldPairings(t *testing.T) {
	pairings := []string{"client_id=1&client_public=00&permissions=1"}

	// paired before settings were saved
	srv, _ := newSettingsServer(t, Config{Pairings: pairings})
	require.Equal(t, 1, srv.settingChar(settingRecordingAudio).Value)
	require.True(t, hasAudio(srv.newConsumer()))

	// disabled in the Home app
	srv, _ = newSettingsServer(t, Config{Pairings: pairings, Settings: map[string]int{"recording_audio": 0}})
	require.False(t, hasAudio(srv.newConsumer()))
}

func TestSettings_ResetAfterUnpair(t *testing.T) {
	srv, store := newSettingsServer(t, Config{})
	srv.AddPair("id1", []byte("key"), 1)
	srv.testSet(settingRecordingAudio, float64(1))
	srv.testSet(settingCameraActive, false)

	srv.DelPair("id1")
	require.Nil(t, store.saves[len(store.saves)-1])
	require.Equal(t, 0, srv.settingChar(settingRecordingAudio).Value)
	require.Equal(t, true, srv.settingChar(settingCameraActive).Value)
	require.False(t, hasAudio(srv.newConsumer()))
}

func TestSettings_PrebufferAfterRestart(t *testing.T) {
	streams := newMockStreamProvider()
	srv, _ := newSettingsServer(t, Config{
		Streams: streams, Prebuffer: true,
		Pairings: []string{"client_id=1&client_public=00&permissions=1"},
		Settings: map[string]int{"recording": 1, "recording_audio": 1},
	})
	require.Eventually(t, func() bool { return srv.testPrepared() != nil }, time.Second, time.Millisecond)
	first := srv.testPrepared()
	require.True(t, hasAudio(first))

	// changed setting should replace the prepared consumer
	srv.testSet(settingRecordingAudio, float64(0))
	require.Eventually(t, func() bool {
		c := srv.testPrepared()
		return c != nil && c != first
	}, time.Second, time.Millisecond)
	require.False(t, hasAudio(srv.testPrepared()))
	require.Equal(t, 1, streams.count("camera"))
}
