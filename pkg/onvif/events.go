package onvif

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// EventSubscription holds state for an ONVIF PullPoint event subscription.
type EventSubscription struct {
	client *Client
	// address is the PullPoint subscription manager URL (from CreatePullPointSubscription response).
	address string
}

// CreatePullPointSubscription creates an ONVIF PullPoint subscription on the camera's event service.
// The timeout specifies how long the subscription stays alive before needing renewal.
func (c *Client) CreatePullPointSubscription(timeout time.Duration) (*EventSubscription, error) {
	if c.eventURL == "" {
		return nil, errors.New("onvif: event service not available")
	}

	secs := int(timeout.Seconds())
	if secs < 10 {
		secs = 10
	}

	body := fmt.Sprintf(`<tev:CreatePullPointSubscription>`+
		`<tev:InitialTerminationTime>PT%dS</tev:InitialTerminationTime>`+
		`</tev:CreatePullPointSubscription>`, secs)

	b, err := c.EventRequest(c.eventURL, body)
	if err != nil {
		return nil, fmt.Errorf("onvif: create pull point: %w", err)
	}

	// Extract subscription reference address from response.
	// Response contains: <wsnt:SubscriptionReference><wsa:Address>http://...</wsa:Address>
	addr := FindTagValue(b, "Address")
	if addr == "" {
		return nil, errors.New("onvif: no subscription address in response")
	}

	// Some cameras return relative paths or localhost — fix using camera's host.
	resolved := c.resolveEventAddress(addr)

	return &EventSubscription{
		client:  c,
		address: resolved,
	}, nil
}

// PullMessages polls the camera for events. This is a long-poll: it blocks
// up to the specified timeout waiting for events. Returns raw XML response.
func (s *EventSubscription) PullMessages(timeout time.Duration, limit int) ([]byte, error) {
	secs := int(timeout.Seconds())
	if secs < 1 {
		secs = 1
	}
	if limit < 1 {
		limit = 1
	}

	body := fmt.Sprintf(`<tev:PullMessages>`+
		`<tev:Timeout>PT%dS</tev:Timeout>`+
		`<tev:MessageLimit>%d</tev:MessageLimit>`+
		`</tev:PullMessages>`, secs, limit)

	return s.client.EventRequest(s.address, body)
}

// Renew extends the subscription lifetime by the specified duration.
func (s *EventSubscription) Renew(timeout time.Duration) error {
	secs := int(timeout.Seconds())

	body := fmt.Sprintf(`<wsnt:Renew>`+
		`<wsnt:TerminationTime>PT%dS</wsnt:TerminationTime>`+
		`</wsnt:Renew>`, secs)

	_, err := s.client.EventRequest(s.address, body)
	return err
}

// Unsubscribe terminates the subscription on the camera (best-effort).
func (s *EventSubscription) Unsubscribe() error {
	_, err := s.client.EventRequest(s.address, `<wsnt:Unsubscribe/>`)
	return err
}

// EventRequest sends a SOAP request with event-specific namespaces.
func (c *Client) EventRequest(reqURL, body string) ([]byte, error) {
	if reqURL == "" {
		return nil, errors.New("onvif: unsupported service")
	}

	e := NewEventEnvelopeWithUser(c.url.User)
	e.Append(body)

	// Use a longer timeout for PullMessages (long-poll).
	client := &http.Client{Timeout: 90 * time.Second}
	res, err := client.Post(reqURL, `application/soap+xml;charset=utf-8`, bytes.NewReader(e.Bytes()))
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		return nil, errors.New("onvif: event request failed " + res.Status)
	}

	b, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}

	return b, nil
}

// resolveEventAddress fixes subscription addresses returned by the camera.
// The camera may return its internal IP, localhost, or a relative path. In these cases
// we use the host from the original client URL since we know it's reachable.
// If the camera returns the same host, its port is kept, because some cameras serve
// each subscription on a separate port (ex. Tapo C200 rejects Renew on the main port).
func (c *Client) resolveEventAddress(addr string) string {
	u, err := url.Parse(addr)
	if err != nil {
		return addr
	}

	// Use the host we connected to (handles Docker, NAT, port mapping, etc.).
	if u.Hostname() != c.url.Hostname() {
		u.Host = c.url.Host
	}

	if u.Scheme == "" {
		u.Scheme = "http"
	}

	return u.String()
}

// ParseMotionEvents extracts motion state from a PullMessages response.
// Returns (motionDetected, found). If no motion-related notification is present, found=false.
//
// Recognizes common ONVIF motion event topics:
//   - tns1:RuleEngine/CellMotionDetector/Motion (IsMotion property)
//   - tns1:VideoSource/MotionAlarm (State property)
//   - tns1:RuleEngine/MotionRegionDetector/Motion
func ParseMotionEvents(b []byte) (motion bool, found bool) {
	s := string(b)

	// Find notification messages containing motion-related topics.
	reTopic := regexp.MustCompile(`(?s)<[^>]*Topic[^>]*>([^<]*)</`)
	// XML attributes can be in any order (ex. Tapo C200 sends Value before Name).
	reItem := regexp.MustCompile(`SimpleItem[^>]+Name="(IsMotion|State)"[^>]*>`)
	reValue := regexp.MustCompile(`Value="(\w+)"`)

	if !reTopic.MatchString(s) {
		return false, false
	}

	// Split response into individual NotificationMessage blocks.
	messages := splitNotificationMessages(s)

	for _, msg := range messages {
		// Check if this message's topic is motion-related.
		topicMatch := reTopic.FindStringSubmatch(msg)
		if len(topicMatch) < 2 {
			continue
		}
		topic := topicMatch[1]

		if !isMotionTopic(topic) {
			continue
		}

		// Extract the motion value from this message.
		itemMatch := reItem.FindStringSubmatch(msg)
		if len(itemMatch) < 2 {
			continue
		}
		valueMatch := reValue.FindStringSubmatch(itemMatch[0])
		if len(valueMatch) < 2 {
			continue
		}

		val := strings.ToLower(valueMatch[1])
		found = true
		// A short motion can start and end in the same response, so it should not be lost.
		if val == "true" || val == "1" {
			motion = true
		}
	}

	return motion, found
}

// isMotionTopic checks if a topic string relates to motion detection.
func isMotionTopic(topic string) bool {
	topic = strings.ToLower(topic)
	return strings.Contains(topic, "motiondetector") ||
		strings.Contains(topic, "motionalarm") ||
		strings.Contains(topic, "motionregiondetector") ||
		strings.Contains(topic, "cellmotiondetector")
}

// splitNotificationMessages splits the XML response into individual notification message blocks.
func splitNotificationMessages(s string) []string {
	re := regexp.MustCompile(`(?s)<[^>]*NotificationMessage[^>]*>.*?</[^>]*NotificationMessage>`)
	return re.FindAllString(s, -1)
}
