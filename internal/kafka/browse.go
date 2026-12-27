package kafka

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/httputil"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/IBM/sarama"
)

func kafkaBrowseMessagesHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req KafkaBrowseRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	if len(req.Config.Brokers) == 0 || req.Topic == "" {
		httputil.JSONError(w, "brokers and topic required", 400)
		return
	}
	if req.MaxMsgs <= 0 || req.MaxMsgs > 500 {
		req.MaxMsgs = 50
	}
	if req.MaxWait <= 0 || req.MaxWait > 30 {
		req.MaxWait = 5
	}

	decoder, cleanup, err := newSchemaDecoder(req.Config, req.Topic, req.SchemaSubject, req.KeySchemaSubject)
	if err != nil {
		httputil.JSONError(w, redactRegistryError(err, req.Config.SchemaRegistry), http.StatusBadRequest)
		return
	}
	defer cleanup()

	client, err := sarama.NewClient(req.Config.Brokers, newSaramaConfig(req.Config))
	if err != nil {
		httputil.JSONError(w, "connect failed: "+err.Error(), 502)
		return
	}
	defer client.Close()
	consumer, err := sarama.NewConsumerFromClient(client)
	if err != nil {
		httputil.JSONError(w, "consumer failed: "+err.Error(), 502)
		return
	}
	defer consumer.Close()

	partitions := []int32{}
	if req.Partition != nil {
		partitions = append(partitions, *req.Partition)
	} else if partitions, err = client.Partitions(req.Topic); err != nil {
		httputil.JSONError(w, "list partitions failed: "+err.Error(), 502)
		return
	}

	waitCtx, cancelWait := context.WithTimeout(r.Context(), time.Duration(req.MaxWait)*time.Second)
	defer cancelWait()
	messages := browsePartitionsWithDecoder(waitCtx, client, consumer, req, partitions, decoder)
	sort.Slice(messages, func(i, j int) bool {
		if messages[i].Partition == messages[j].Partition {
			return messages[i].Offset < messages[j].Offset
		}
		return messages[i].Partition < messages[j].Partition
	})

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{"ok": true, "topic": req.Topic, "messages": messages, "count": len(messages)})
}

// browsePartitions reads every partition at once, under one deadline. Without Tail a partition
// stops at its high-water mark, so records already in the topic come back right away; with
// Tail it waits for new records until the deadline. Stops at MaxMsgs matches.
func browsePartitions(ctx context.Context, client sarama.Client, consumer sarama.Consumer, req KafkaBrowseRequest, partitions []int32) []KafkaMessage {
	return browsePartitionsWithDecoder(ctx, client, consumer, req, partitions, nil)
}

func browsePartitionsWithDecoder(ctx context.Context, client sarama.Client, consumer sarama.Consumer, req KafkaBrowseRequest, partitions []int32, decoder *schemaDecoder) []KafkaMessage {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	messages := make([]KafkaMessage, 0, req.MaxMsgs)
	for _, partition := range partitions {
		start := browseStartOffset(client, req, partition)
		end, err := client.GetOffset(req.Topic, partition, sarama.OffsetNewest)
		if err != nil || (!req.Tail && (end == 0 || (start >= 0 && start >= end))) {
			continue // nothing to read in this partition
		}
		pc, err := consumer.ConsumePartition(req.Topic, partition, start)
		if err != nil {
			continue
		}
		wg.Go(func() {
			defer pc.Close()
			for {
				select {
				case msg := <-pc.Messages():
					if msg == nil {
						return
					}
					candidate := kafkaMessageFromSarama(msg)
					if decoder != nil && decoder.registry != nil {
						candidate = decoder.decode(ctx, msg)
					}
					mu.Lock()
					if kafkaMessageMatches(candidate, req) && len(messages) < req.MaxMsgs {
						messages = append(messages, candidate)
						if len(messages) >= req.MaxMsgs {
							cancel()
						}
					}
					mu.Unlock()
					if !req.Tail && msg.Offset+1 >= end {
						return
					}
				case <-ctx.Done():
					return
				}
			}
		})
	}
	wg.Wait()
	return messages
}

func browseStartOffset(client sarama.Client, req KafkaBrowseRequest, partition int32) int64 {
	start := sarama.OffsetOldest
	if req.Tail {
		start = sarama.OffsetNewest
	}
	if req.Offset != nil {
		start = *req.Offset
	}
	if req.TimestampMs != nil {
		if offset, err := client.GetOffset(req.Topic, partition, *req.TimestampMs); err == nil {
			start = offset
		}
	}
	return start
}

func kafkaMessageFromSarama(msg *sarama.ConsumerMessage) KafkaMessage {
	return newKafkaMessage(msg)
}

func kafkaMessageMatches(msg KafkaMessage, req KafkaBrowseRequest) bool {
	if req.KeyContains != "" && !containsFold(msg.Key, req.KeyContains) {
		return false
	}
	if req.ValueContains != "" && !containsFold(msg.Value, req.ValueContains) {
		return false
	}
	if req.HeaderKey != "" {
		value, ok := msg.Headers[req.HeaderKey]
		if !ok {
			return false
		}
		if req.HeaderValue != "" && !containsFold(value, req.HeaderValue) {
			return false
		}
	}
	return true
}

func containsFold(haystack, needle string) bool {
	return len(needle) == 0 || len(haystack) >= len(needle) && containsLower(haystack, needle)
}

func containsLower(haystack, needle string) bool {
	h := []rune(haystack)
	n := []rune(needle)
	for i := range h {
		if i+len(n) > len(h) {
			return false
		}
		match := true
		for j := range n {
			if lowerRune(h[i+j]) != lowerRune(n[j]) {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func lowerRune(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + 32
	}
	return r
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
