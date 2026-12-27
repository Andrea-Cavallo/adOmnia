package kafka

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/devlog"
	"github.com/Andrea-Cavallo/adOmnia/internal/httputil"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/IBM/sarama"
)

func kafkaConsumeHandler(w http.ResponseWriter, r *http.Request) {
	devlog.Log("kafkaConsumeHandler", "richiesta consume Kafka ricevuta", map[string]any{"remote": r.RemoteAddr})
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	var req KafkaConsumeRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		devlog.Err("kafkaConsumeHandler", "decode JSON fallito", err, nil)
		httputil.JSONError(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	devlog.Log("kafkaConsumeHandler", "parametri consume decodificati", map[string]any{
		"brokers":   req.Config.Brokers,
		"topic":     req.Config.Topic,
		"maxMsgs":   req.MaxMsgs,
		"fromStart": req.FromStart,
	})

	if len(req.Config.Brokers) == 0 || req.Config.Topic == "" {
		httputil.JSONError(w, "brokers and topic required", 400)
		return
	}

	maxWait := req.MaxWait
	if maxWait <= 0 || maxWait > 30 {
		maxWait = 5
	}
	maxMsgs := req.MaxMsgs
	if maxMsgs <= 0 || maxMsgs > 100 {
		maxMsgs = 10
	}

	decoder, cleanup, err := newSchemaDecoder(req.Config, req.Config.Topic, req.SchemaSubject, req.KeySchemaSubject)
	if err != nil {
		httputil.JSONError(w, redactRegistryError(err, req.Config.SchemaRegistry), http.StatusBadRequest)
		return
	}
	defer cleanup()

	sc := newSaramaConfig(req.Config)
	if req.FromStart {
		sc.Consumer.Offsets.Initial = sarama.OffsetOldest
	} else {
		sc.Consumer.Offsets.Initial = sarama.OffsetNewest
	}

	groupID := req.Config.GroupID
	if groupID == "" {
		groupID = fmt.Sprintf("adomnia-consumer-%d", time.Now().UnixNano())
	}

	group, err := sarama.NewConsumerGroup(req.Config.Brokers, groupID, sc)
	if err != nil {
		httputil.JSONError(w, "connect failed: "+err.Error(), 502)
		return
	}
	defer group.Close()

	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(maxWait)*time.Second)
	defer cancel()

	handler := &consumerGroupHandler{
		maxMsgs:  maxMsgs,
		messages: make([]KafkaMessage, 0, maxMsgs),
		done:     make(chan struct{}),
		ctx:      ctx,
		decoder:  decoder,
	}

	var consumeWG sync.WaitGroup
	consumeWG.Go(func() {
		_ = group.Consume(ctx, []string{req.Config.Topic}, handler)
	})

	select {
	case <-handler.done:
		cancel()
	case <-ctx.Done():
	}
	consumeWG.Wait()
	messages := handler.getMessages()

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{
		"ok":       true,
		"messages": messages,
		"count":    len(messages),
	})
}

type consumerGroupHandler struct {
	maxMsgs  int
	mu       sync.Mutex
	messages []KafkaMessage
	done     chan struct{}
	closed   bool
	ctx      context.Context
	decoder  *schemaDecoder
}

func (h *consumerGroupHandler) Setup(_ sarama.ConsumerGroupSession) error { return nil }

func (h *consumerGroupHandler) Cleanup(_ sarama.ConsumerGroupSession) error { return nil }

func (h *consumerGroupHandler) ConsumeClaim(session sarama.ConsumerGroupSession, claim sarama.ConsumerGroupClaim) error {
	for msg := range claim.Messages() {
		candidate := kafkaMessageFromSarama(msg)
		if h.decoder != nil && h.decoder.registry != nil {
			candidate = h.decoder.decode(h.ctx, msg)
		}
		h.mu.Lock()
		if len(h.messages) >= h.maxMsgs {
			// Check-and-set inside the critical section: two claim goroutines must
			// not both close the done channel.
			if !h.closed {
				h.closed = true
				close(h.done)
			}
			h.mu.Unlock()
			return nil
		}

		h.messages = append(h.messages, candidate)
		h.mu.Unlock()
		session.MarkMessage(msg, "")
	}
	return nil
}

func (h *consumerGroupHandler) getMessages() []KafkaMessage {
	h.mu.Lock()
	defer h.mu.Unlock()
	messages := make([]KafkaMessage, len(h.messages))
	copy(messages, h.messages)
	return messages
}
