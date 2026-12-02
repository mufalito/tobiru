package sse

import (
	"encoding/json"
	"sync"
)

type Broker struct {
	mu   sync.RWMutex
	subs map[string]map[chan []byte]struct{}
}

func NewBroker() *Broker {
	return &Broker{
		subs: make(map[string]map[chan []byte]struct{}),
	}
}

func (b *Broker) Subscribe(invoiceID string) (chan []byte, func()) {
	ch := make(chan []byte, 16)
	b.mu.Lock()
	if b.subs[invoiceID] == nil {
		b.subs[invoiceID] = make(map[chan []byte]struct{})
	}
	b.subs[invoiceID][ch] = struct{}{}
	b.mu.Unlock()

	cancel := func() {
		b.mu.Lock()
		if m, ok := b.subs[invoiceID]; ok {
			delete(m, ch)
			if len(m) == 0 {
				delete(b.subs, invoiceID)
			}
		}
		b.mu.Unlock()
		close(ch)
	}
	return ch, cancel
}

func (b *Broker) Publish(invoiceID string, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subs[invoiceID] {
		select {
		case ch <- raw:
		default:
			// Drop slow subscriber frame rather than blocking watcher
		}
	}
}
