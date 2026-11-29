package mq

import (
	"context"
	"time"

	"github.com/bytedance/sonic"
	"github.com/google/uuid"
)

// EventEnvelope 是跨模块、跨服务共享的标准事件信封。
type EventEnvelope struct {
	ID         string    `json:"id"`
	Type       string    `json:"type"`
	Source     string    `json:"source"`
	Subject    string    `json:"subject"`
	Version    string    `json:"version"`
	TraceID    string    `json:"trace_id,omitempty"`
	OccurredAt time.Time `json:"occurred_at"`
	Payload    []byte    `json:"payload"`
}

// NewEventEnvelope 构造标准事件信封。
func NewEventEnvelope(subject string, eventType string, source string, traceID string, payload any) (*EventEnvelope, error) {
	data, err := sonic.Marshal(payload)
	if err != nil {
		return nil, err
	}

	return &EventEnvelope{
		ID:         uuid.NewString(),
		Type:       eventType,
		Source:     source,
		Subject:    subject,
		Version:    "v1",
		TraceID:    traceID,
		OccurredAt: time.Now().UTC(),
		Payload:    data,
	}, nil
}

// PublishEnvelope 将标准事件信封序列化后发布到 MQ。
func PublishEnvelope(ctx context.Context, queue MessageQueue, envelope *EventEnvelope) error {
	if queue == nil || envelope == nil {
		return nil
	}

	data, err := sonic.Marshal(envelope)
	if err != nil {
		return err
	}

	return queue.Publish(ctx, envelope.Subject, data)
}
