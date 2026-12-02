package inbound

import (
	"context"
	gonet "net"
	"testing"
	"time"
)

func TestConnectionTrackerClosesAndWaits(t *testing.T) {
	tracked, peer := gonet.Pipe()
	defer peer.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tracker := new(connectionTracker)
	id, accepted := tracker.add(tracked, cancel)
	if !accepted {
		t.Fatal("connection was unexpectedly rejected")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		var buffer [1]byte
		tracked.Read(buffer[:])
		tracker.remove(id)
	}()

	tracker.stopAccepting()
	tracker.closeAll()
	if ctx.Err() == nil {
		t.Fatal("tracked connection context was not canceled")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("tracked connection was not closed")
	}

	other, otherPeer := gonet.Pipe()
	defer otherPeer.Close()
	defer other.Close()
	if _, accepted := tracker.add(other, nil); accepted {
		t.Fatal("connection accepted after tracker started closing")
	}
}
