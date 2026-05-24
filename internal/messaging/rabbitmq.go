package messaging

import (
	"context"
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
	"go.opentelemetry.io/otel/propagation"
)

func ConnectRabbitMQ(url string) (*amqp.Connection, error) {
	conn, err := amqp.Dial(url)
	if err != nil {
		return nil, fmt.Errorf("messaging.ConnectRabbitMQ: dial %s: %w", url, err)
	}
	return conn, nil
}

// AMQPHeaderCarrier adapts amqp.Table to propagation.TextMapCarrier.
type AMQPHeaderCarrier amqp.Table

func (c AMQPHeaderCarrier) Get(key string) string {
	v, ok := c[key]
	if !ok {
		return ""
	}
	s, _ := v.(string)
	return s
}

func (c AMQPHeaderCarrier) Set(key, val string) {
	c[key] = val
}

func (c AMQPHeaderCarrier) Keys() []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	return keys
}

var _ propagation.TextMapCarrier = AMQPHeaderCarrier{}

func InjectTraceContext(ctx context.Context, headers amqp.Table) {
	propagation.TraceContext{}.Inject(ctx, AMQPHeaderCarrier(headers))
}

func ExtractTraceContext(ctx context.Context, headers amqp.Table) context.Context {
	return propagation.TraceContext{}.Extract(ctx, AMQPHeaderCarrier(headers))
}
