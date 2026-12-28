package runtime

// EventPublisher defines the interface for publishing events (narrow interface principle).
type EventPublisher interface {
	Publish(event Event, jsonBuf *RefCountedBuffer)
	ActiveRemoteConnections() int32
	ActiveInternalConnections() int32
	GetNextSequenceID() int64
}

// EventSubscriber defines the interface for subscribing to events.
type EventSubscriber interface {
	SubscribeJSON(options FilterOptions) chan *EventMessage
	UnsubscribeJSON(ch chan *EventMessage)
	SubscribeRaw(options FilterOptions) chan Event
	UnsubscribeRaw(ch chan Event)
}
