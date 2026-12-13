package runtime

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestRequestWriteTimeout(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	c := &Client{conn: a, c: newCodec(a), pending: make(map[uint64]chan envelope), done: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, e := c.roundTrip(ctx, methodQueryLogs, nil); done <- e }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("write ignored deadline")
	}
}

func TestQueuedWriteCancellation(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	c := newCodec(a)
	c.writing <- struct{}{}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := c.sendContext(ctx, envelope{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	<-c.writing
	go func() { _ = c.send(envelope{ID: 42}) }()
	_ = b.SetReadDeadline(time.Now().Add(time.Second))
	if m, err := newCodec(b).receive(); err != nil || m.ID != 42 {
		t.Fatalf("reply %v: %v", m.ID, err)
	}
}
