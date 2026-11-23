package events

import "testing"

func TestPublishReachesOnlyThatUser(t *testing.T) {
	b := NewBroker()
	a1, a2, other := b.Subscribe("a"), b.Subscribe("a"), b.Subscribe("b")
	b.Publish("a", Job{ID: "j1"})
	b.Publish("", Job{ID: "instance"})

	for _, s := range []*Subscription{a1, a2} {
		if got := <-s.Events(); got.(Job).ID != "j1" {
			t.Fatalf("got %v, want j1", got)
		}
	}
	select {
	case ev := <-other.Events():
		t.Fatalf("user b got %v", ev)
	default:
	}
}

func TestCloseIsIdempotentAndStopsDelivery(t *testing.T) {
	b := NewBroker()
	s := b.Subscribe("a")
	s.Close()
	s.Close()
	b.Publish("a", Job{ID: "j1"})
	if _, open := <-s.Events(); open {
		t.Fatal("events channel still open after Close")
	}
}

func TestSlowSubscriberIsDropped(t *testing.T) {
	b := NewBroker()
	slow, fresh := b.Subscribe("a"), b.Subscribe("a")
	for i := 0; i <= Buffer; i++ {
		b.Publish("a", Job{ID: "j"})
		<-fresh.Events()
	}
	n := 0
	for range slow.Events() {
		n++
	}
	if n != Buffer {
		t.Fatalf("slow subscriber got %d events before being dropped, want %d", n, Buffer)
	}
	b.Publish("a", Job{ID: "after"})
	if got := <-fresh.Events(); got.(Job).ID != "after" {
		t.Fatalf("fresh subscriber got %v", got)
	}
}

func TestNilBrokerPublishIsNoop(*testing.T) {
	var b *Broker
	b.Publish("a", Job{})
}

func TestCloseEndsEverySubscription(t *testing.T) {
	b := NewBroker()
	a, other := b.Subscribe("a"), b.Subscribe("b")
	b.Close()
	b.Close()
	late := b.Subscribe("a")
	for name, s := range map[string]*Subscription{"a": a, "b": other, "late": late} {
		if _, open := <-s.Events(); open {
			t.Errorf("%s: events channel still open after broker Close", name)
		}
		s.Close()
	}
	b.Publish("a", Job{ID: "after"})
}
