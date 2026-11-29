package mq

import (
	"context"
	"testing"
)

func TestNewEventEnvelope(t *testing.T) {
	envelope, err := NewEventEnvelope(
		SubjectNotificationSend,
		"notification.template.created",
		"notification-domain",
		"trace-123",
		map[string]any{
			"id":   1,
			"name": "welcome",
		},
	)
	if err != nil {
		t.Fatalf("NewEventEnvelope failed: %v", err)
	}
	if envelope.ID == "" {
		t.Fatal("expected envelope id")
	}
	if envelope.Subject != SubjectNotificationSend {
		t.Fatalf("unexpected subject: %s", envelope.Subject)
	}
	if envelope.Type != "notification.template.created" {
		t.Fatalf("unexpected type: %s", envelope.Type)
	}
	if envelope.Source != "notification-domain" {
		t.Fatalf("unexpected source: %s", envelope.Source)
	}
	if envelope.TraceID != "trace-123" {
		t.Fatalf("unexpected trace id: %s", envelope.TraceID)
	}
	if envelope.Version != "v1" {
		t.Fatalf("unexpected version: %s", envelope.Version)
	}
	if len(envelope.Payload) == 0 {
		t.Fatal("expected payload bytes")
	}
}

func TestPublishEnvelope(t *testing.T) {
	envelope, err := NewEventEnvelope(
		SubjectNotificationSend,
		"notification.push.requested",
		"notification-domain",
		"",
		map[string]any{"recipient": "user-1"},
	)
	if err != nil {
		t.Fatalf("NewEventEnvelope failed: %v", err)
	}

	if err := PublishEnvelope(context.Background(), NewNoop(), envelope); err != nil {
		t.Fatalf("PublishEnvelope failed: %v", err)
	}
}
