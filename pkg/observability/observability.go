package observability

import (
	"context"
	"sync"
)

type Field struct {
	Key   string
	Value any
}

func Error(err error) Field {
	return Field{Key: "error", Value: err.Error()}
}

func String(key string, value string) Field {
	return Field{Key: key, Value: value}
}

func Int(key string, value int) Field {
	return Field{Key: key, Value: value}
}

type Logger interface {
	Info(ctx context.Context, msg string, fields ...Field)
	Error(ctx context.Context, msg string, fields ...Field)
}

type Span interface {
	RecordError(err error)
	End()
}

type Meter interface {
	IncCounter(name string, value int64, fields ...Field)
	RecordHistogram(name string, value float64, fields ...Field)
}

type Provider interface {
	Logger() Logger
	Meter() Meter
	Start(ctx context.Context, name string, fields ...Field) (context.Context, Span)
}

type noopProvider struct {
	logger *MemoryLogger
	meter  *MemoryMeter
}

func NewNoopProvider() Provider {
	return &noopProvider{
		logger: &MemoryLogger{},
		meter:  &MemoryMeter{},
	}
}

func (p *noopProvider) Logger() Logger {
	return p.logger
}

func (p *noopProvider) Meter() Meter {
	return p.meter
}

func (p *noopProvider) Start(ctx context.Context, _ string, _ ...Field) (context.Context, Span) {
	return ctx, &noopSpan{}
}

type noopSpan struct{}

func (n *noopSpan) RecordError(error) {}

func (n *noopSpan) End() {}

type LogEntry struct {
	Level  string
	Msg    string
	Fields []Field
}

type MemoryLogger struct {
	mu      sync.Mutex
	Entries []LogEntry
}

func (l *MemoryLogger) Info(_ context.Context, msg string, fields ...Field) {
	l.append("info", msg, fields...)
}

func (l *MemoryLogger) Error(_ context.Context, msg string, fields ...Field) {
	l.append("error", msg, fields...)
}

func (l *MemoryLogger) append(level string, msg string, fields ...Field) {
	l.mu.Lock()
	defer l.mu.Unlock()

	l.Entries = append(l.Entries, LogEntry{
		Level:  level,
		Msg:    msg,
		Fields: append([]Field(nil), fields...),
	})
}

type MetricRecord struct {
	Name   string
	Value  float64
	Fields []Field
}

type MemoryMeter struct {
	mu      sync.Mutex
	Records []MetricRecord
}

func (m *MemoryMeter) IncCounter(name string, value int64, fields ...Field) {
	m.record(name, float64(value), fields...)
}

func (m *MemoryMeter) RecordHistogram(name string, value float64, fields ...Field) {
	m.record(name, value, fields...)
}

func (m *MemoryMeter) record(name string, value float64, fields ...Field) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.Records = append(m.Records, MetricRecord{
		Name:   name,
		Value:  value,
		Fields: append([]Field(nil), fields...),
	})
}
