package kafka

import (
	"testing"

	"github.com/IBM/sarama"
)

type covSession struct {
	sarama.ConsumerGroupSession
	marked int
}

func (s *covSession) MarkMessage(*sarama.ConsumerMessage, string) { s.marked++ }

type covClaim struct {
	sarama.ConsumerGroupClaim
	messages chan *sarama.ConsumerMessage
}

func (c *covClaim) Messages() <-chan *sarama.ConsumerMessage { return c.messages }

func TestConsumerGroupHandlerCov(t *testing.T) {
	handler := &consumerGroupHandler{maxMsgs: 2, messages: []KafkaMessage{}, done: make(chan struct{})}
	if err := handler.Setup(nil); err != nil {
		t.Fatalf("Setup = %v", err)
	}
	if err := handler.Cleanup(nil); err != nil {
		t.Fatalf("Cleanup = %v", err)
	}
	claim := &covClaim{messages: make(chan *sarama.ConsumerMessage, 3)}
	claim.messages <- &sarama.ConsumerMessage{Topic: "orders", Partition: 0, Offset: 1, Value: []byte("one")}
	claim.messages <- &sarama.ConsumerMessage{Topic: "orders", Partition: 0, Offset: 2, Value: []byte("two")}
	claim.messages <- &sarama.ConsumerMessage{Topic: "orders", Partition: 0, Offset: 3, Value: []byte("three")}
	close(claim.messages)
	session := &covSession{}
	if err := handler.ConsumeClaim(session, claim); err != nil {
		t.Fatalf("ConsumeClaim = %v", err)
	}
	messages := handler.getMessages()
	if len(messages) != 2 || session.marked != 2 {
		t.Fatalf("messages=%d marked=%d", len(messages), session.marked)
	}
	select {
	case <-handler.done:
	default:
		t.Fatal("done channel must be closed once maxMsgs is reached")
	}
	if !handler.closed {
		t.Fatal("handler should record closed state")
	}
	// A second claim with full history returns immediately without double-closing done.
	again := &covClaim{messages: make(chan *sarama.ConsumerMessage, 1)}
	again.messages <- &sarama.ConsumerMessage{Value: []byte("four")}
	close(again.messages)
	if err := handler.ConsumeClaim(&covSession{}, again); err != nil {
		t.Fatalf("second ConsumeClaim = %v", err)
	}
	if len(handler.getMessages()) != 2 {
		t.Fatal("maxMsgs exceeded")
	}
}

func TestConsumerGroupHandlerEmptyClaimCov(t *testing.T) {
	handler := &consumerGroupHandler{maxMsgs: 5, messages: []KafkaMessage{}, done: make(chan struct{})}
	claim := &covClaim{messages: make(chan *sarama.ConsumerMessage)}
	close(claim.messages)
	if err := handler.ConsumeClaim(&covSession{}, claim); err != nil {
		t.Fatalf("empty claim: %v", err)
	}
	if len(handler.getMessages()) != 0 {
		t.Fatalf("messages = %v", handler.getMessages())
	}
	select {
	case <-handler.done:
		t.Fatal("done must stay open when no maxMsgs boundary was hit")
	default:
	}
}
