package fleet

import (
	"context"
	"errors"
	"io"
)

// ErrUnreachable tells that a node is not in touch at the moment.
var ErrUnreachable = errors.New("the node is unreachable")

// Network keeps a node in touch with the others, whichever way it does so.
type Network interface {
	// Run keeps in touch until ctx ends, which is not an error.
	Run(ctx context.Context, listener Listener) error
	// Send reports no error once the message is on its way, which does not
	// mean that the node received it.
	Send(to NodeId, message []byte) error
	// Open starts a stream to the node, for what is too big for messages. The
	// caller closes it.
	Open(ctx context.Context, to NodeId) (io.ReadWriteCloser, error)
}

// Listener hears what happens in the network. What concerns one node comes in
// order, never at once: Joined, its messages, then Left. Different nodes are
// heard concurrently.
type Listener interface {
	Joined(node NodeId)
	Received(from NodeId, message []byte)
	Left(node NodeId)
	// Opened is heard apart from everything else, and may last as long as the
	// stream, which is closed when it returns or ctx ends.
	Opened(ctx context.Context, from NodeId, stream io.ReadWriteCloser)
}
