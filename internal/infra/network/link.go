package network

import (
	"net"
	"sync"

	"ranka/internal/domain/fleet"
)

// link is this node's side of its relation with another one, which outlives
// every connection between them.
type link struct {
	node fleet.Node
	// turn keeps a connection from being heard before the previous one is
	// done, so the listener never hears a node join twice in a row.
	turn sync.Mutex
	// requested brings the streams the other node dials because this one asked.
	requested chan net.Conn

	mutex  sync.Mutex
	latest *connection
	joined *connection
}

func (l *link) replace(connection *connection) {
	l.mutex.Lock()
	previous := l.latest
	l.latest = connection
	l.mutex.Unlock()
	if previous != nil {
		previous.close()
	}
}

func (l *link) join(connection *connection) {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	l.joined = connection
}

func (l *link) current() *connection {
	l.mutex.Lock()
	defer l.mutex.Unlock()
	return l.joined
}
