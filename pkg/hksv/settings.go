package hksv

import (
	"maps"

	"github.com/AlexxIT/go2rtc/pkg/hap"
)

// SettingsStore persists camera settings from the Home app.
// The Home app sends them only once, so they should survive a restart.
type SettingsStore interface {
	SaveSettings(streamName string, settings map[string]int) error
}

const (
	settingCameraActive      = "camera_active"
	settingEventSnapshots    = "event_snapshots"
	settingPeriodicSnapshots = "periodic_snapshots"
	settingRecording         = "recording"
	settingRecordingAudio    = "recording_audio"
)

// settingsChars - setting name to the service and characteristic types
var settingsChars = map[string][2]string{
	settingCameraActive:      {"21A", "21B"}, // CameraOperatingMode, HomeKitCameraActive
	settingEventSnapshots:    {"21A", "223"}, // CameraOperatingMode, EventSnapshotsActive
	settingPeriodicSnapshots: {"21A", "225"}, // CameraOperatingMode, PeriodicSnapshotsActive
	settingRecording:         {"204", "B0"},  // CameraEventRecordingManagement, Active
	settingRecordingAudio:    {"204", "226"}, // CameraEventRecordingManagement, RecordingAudioActive
}

func (s *Server) settingChar(name string) *hap.Character {
	if s.accessory == nil {
		return nil
	}
	types := settingsChars[name]
	service := s.accessory.GetService(types[0])
	if service == nil {
		return nil
	}
	return service.GetCharacter(types[1])
}

// settingName returns an empty string if the characteristic is not a setting.
func (s *Server) settingName(char *hap.Character) string {
	for name := range settingsChars {
		if s.settingChar(name) == char {
			return name
		}
	}
	return ""
}

func (s *Server) setSettingChar(name string, active bool) {
	char := s.settingChar(name)
	if char == nil {
		return
	}
	if char.Format == hap.FormatBool {
		char.Value = active
	} else if active {
		char.Value = 1
	} else {
		char.Value = 0
	}
}

// loadSettings restores settings after a restart.
func (s *Server) loadSettings(settings map[string]int) {
	s.settings = maps.Clone(settings)

	for name, value := range settings {
		s.setSettingChar(name, value != 0)
	}

	// Cameras paired before settings were saved always recorded audio, so keep it.
	if _, ok := settings[settingRecordingAudio]; !ok && len(s.pairings) > 0 {
		s.setSettingChar(settingRecordingAudio, true)
	}

	s.recordingAudio = s.isSettingActive(settingRecordingAudio)
}

func (s *Server) isSettingActive(name string) bool {
	char := s.settingChar(name)
	return char != nil && isActive(char.Value)
}

// updateSetting applies and saves a new value from the Home app.
func (s *Server) updateSetting(name string, active bool) {
	value := 0
	if active {
		value = 1
	}

	s.mu.Lock()
	old, ok := s.settings[name]
	changed := !ok || old != value
	if changed {
		if s.settings == nil {
			s.settings = map[string]int{}
		}
		s.settings[name] = value
		s.saveSettings()
	}
	s.mu.Unlock()

	switch name {
	case settingRecording:
		if s.prebuffer {
			s.setPrebufferActive(active)
		}
	case settingRecordingAudio:
		s.setRecordingAudio(active)
	}
}

// resetSettings returns defaults when the camera is removed from the Home app.
func (s *Server) resetSettings() {
	s.setSettingChar(settingCameraActive, true)
	s.setSettingChar(settingEventSnapshots, true)
	s.setSettingChar(settingPeriodicSnapshots, true)
	s.setSettingChar(settingRecording, false)
	s.setSettingChar(settingRecordingAudio, false)

	s.mu.Lock()
	if s.settings != nil {
		s.settings = nil
		s.saveSettings()
	}
	s.mu.Unlock()

	if s.prebuffer {
		s.setPrebufferActive(false)
	}
	s.setRecordingAudio(false)
}

// saveSettings must be called while holding s.mu.
func (s *Server) saveSettings() {
	if s.settingsStore == nil {
		return
	}
	if err := s.settingsStore.SaveSettings(s.stream, maps.Clone(s.settings)); err != nil {
		s.log.Error().Err(err).Str("stream", s.stream).Msg("[hksv] can't save settings")
	}
}

// setRecordingAudio drops the prepared consumer if it was created with another setting.
func (s *Server) setRecordingAudio(active bool) {
	s.mu.Lock()
	var consumer *HKSVConsumer
	if s.recordingAudio != active {
		s.recordingAudio = active
		consumer = s.preparedConsumer
		s.preparedConsumer = nil
	}
	restart := consumer != nil && s.prebufferActive
	s.mu.Unlock()

	if consumer != nil {
		s.streams.RemoveConsumer(s.stream, consumer)
		_ = consumer.Stop()
	}
	if restart {
		go s.startPrebuffer()
	}
}

// newConsumer creates a consumer without audio if it is disabled in the Home app.
func (s *Server) newConsumer() *HKSVConsumer {
	s.mu.Lock()
	audio := s.recordingAudio
	s.mu.Unlock()

	consumer := NewHKSVConsumer(s.log)
	if !audio {
		consumer.disableAudio()
	}
	return consumer
}
