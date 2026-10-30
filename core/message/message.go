// Package message defines the normalized representation of an MQTT message.
// Raw always preserves the original bytes for hex/text viewing;
// Body holds the codec-decoded structure.
package message

import "time"

// Message is the normalized form of an MQTT message used throughout Buoy.
type Message struct {
	Topic           string
	Raw             []byte
	Body            any
	Properties      map[string]string
	CorrelationData []byte
	At              time.Time
}
