// Package kafka implements adOmnia's Kafka client: producing and consuming messages, with TLS and SASL authentication including SCRAM.
package kafka

import (
	"net/http"
	"time"

	"github.com/Andrea-Cavallo/adOmnia/internal/kafkaschema"
	"github.com/Andrea-Cavallo/adOmnia/internal/netroute"
	"github.com/IBM/sarama"
)

type KafkaBrokerConfig struct {
	Brokers  []string `json:"brokers"`
	Topic    string   `json:"topic"`
	GroupID  string   `json:"groupId,omitempty"`
	SASL     *SASL    `json:"sasl,omitempty"`
	TLS      bool     `json:"tls"`
	TLSFiles `json:",inline"`
	ClientID string `json:"clientId,omitempty"`
	// SchemaRegistry is optional and is resolved only from this request's config.
	SchemaRegistry *SchemaRegistryConfig `json:"schemaRegistry,omitempty"`
}

type SASL struct {
	Enabled   bool   `json:"enabled"`
	Mechanism string `json:"mechanism"`
	Username  string `json:"username"`
	Password  string `json:"password"`
}

type KafkaProduceRequest struct {
	Config    KafkaBrokerConfig `json:"config"`
	Key       string            `json:"key"`
	Value     string            `json:"value"`
	Headers   map[string]string `json:"headers,omitempty"`
	Partition *int32            `json:"partition,omitempty"`

	// KeyBase64 and ValueBase64 are optional raw-byte alternatives to Key and Value.
	KeyBase64     string              `json:"keyBase64,omitempty"`
	ValueBase64   string              `json:"valueBase64,omitempty"`
	HeadersBinary []KafkaBinaryHeader `json:"headersBinary,omitempty"`
	KeyFormat     string              `json:"keyFormat,omitempty"`
	Format        string              `json:"format,omitempty"`

	SchemaSubject    string `json:"schemaSubject,omitempty"`
	SchemaVersion    string `json:"schemaVersion,omitempty"`
	SchemaMessage    string `json:"schemaMessage,omitempty"`
	KeySchemaSubject string `json:"keySchemaSubject,omitempty"`
	KeySchemaVersion string `json:"keySchemaVersion,omitempty"`
	KeySchemaMessage string `json:"keySchemaMessage,omitempty"`
}

type KafkaConsumeRequest struct {
	Config    KafkaBrokerConfig `json:"config"`
	MaxWait   int               `json:"maxWait"`
	MaxMsgs   int               `json:"maxMsgs"`
	FromStart bool              `json:"fromStart"`
	// Optional subject overrides; the default is <topic>-value and <topic>-key.
	SchemaSubject    string `json:"schemaSubject,omitempty"`
	KeySchemaSubject string `json:"keySchemaSubject,omitempty"`
}

// KafkaBinaryHeader preserves a header's original bytes. encoding/json represents
// each []byte as base64, and the slice retains order, duplicate names, and binary keys.
type KafkaBinaryHeader struct {
	Key   []byte `json:"key"`
	Value []byte `json:"value"`
}

type KafkaMessage struct {
	Key       string            `json:"key"`
	Value     string            `json:"value"`
	Partition int32             `json:"partition"`
	Offset    int64             `json:"offset"`
	Timestamp string            `json:"timestamp"`
	Headers   map[string]string `json:"headers,omitempty"`
	// Size is the record's payload in bytes: key + value + header keys and values.
	Size int `json:"size"`

	// Base64 fields always describe the original wire bytes, including when Key or
	// Value contains decoded JSON. HeadersBinary is the lossless header sequence.
	KeyBase64     string              `json:"keyBase64,omitempty"`
	ValueBase64   string              `json:"valueBase64,omitempty"`
	HeadersBinary []KafkaBinaryHeader `json:"headersBinary,omitempty"`
	KeyEncoding   string              `json:"keyEncoding,omitempty"`
	Encoding      string              `json:"encoding,omitempty"`
	KeySchema     *kafkaschema.Info   `json:"keySchema,omitempty"`
	ValueSchema   *kafkaschema.Info   `json:"valueSchema,omitempty"`
	KeyIssue      string              `json:"keyIssue,omitempty"`
	SchemaIssue   string              `json:"schemaIssue,omitempty"`
	Validation    string              `json:"validation,omitempty"`
}

type KafkaAdminRequest struct {
	Config KafkaBrokerConfig `json:"config"`
}

type KafkaTopicAdminRequest struct {
	Config            KafkaBrokerConfig `json:"config"`
	Topic             string            `json:"topic"`
	Partitions        int32             `json:"partitions,omitzero"`
	ReplicationFactor int16             `json:"replicationFactor,omitzero"`
	Configs           map[string]string `json:"configs,omitempty"`
	DeleteConfigs     []string          `json:"deleteConfigs,omitempty"`
	ValidateOnly      bool              `json:"validateOnly,omitzero"`
}

type KafkaConsumerGroupRequest struct {
	Config KafkaBrokerConfig `json:"config"`
	Group  string            `json:"group,omitempty"`
	Topic  string            `json:"topic,omitempty"`
}

type KafkaResetOffsetRequest struct {
	Config    KafkaBrokerConfig `json:"config"`
	Group     string            `json:"group"`
	Topic     string            `json:"topic"`
	Partition int32             `json:"partition"`
	Mode      string            `json:"mode"`
	Offset    int64             `json:"offset,omitzero"`
}

type KafkaBrowseRequest struct {
	Config        KafkaBrokerConfig `json:"config"`
	Topic         string            `json:"topic"`
	Partition     *int32            `json:"partition,omitempty"`
	Offset        *int64            `json:"offset,omitempty"`
	TimestampMs   *int64            `json:"timestampMs,omitempty"`
	MaxMsgs       int               `json:"maxMsgs"`
	Tail          bool              `json:"tail"`
	MaxWait       int               `json:"maxWait"`
	KeyContains   string            `json:"keyContains,omitempty"`
	ValueContains string            `json:"valueContains,omitempty"`
	HeaderKey     string            `json:"headerKey,omitempty"`
	HeaderValue   string            `json:"headerValue,omitempty"`
	// Optional subject overrides used when a Confluent frame is decoded.
	SchemaSubject    string `json:"schemaSubject,omitempty"`
	KeySchemaSubject string `json:"keySchemaSubject,omitempty"`
}

func newSaramaConfig(cfg KafkaBrokerConfig) *sarama.Config {
	sc := sarama.NewConfig()
	sc.Version = sarama.V2_8_0_0
	sc.Metadata.Full = true
	sc.Producer.Return.Successes = true
	sc.Producer.Return.Errors = true
	sc.Consumer.Return.Errors = true
	sc.Net.DialTimeout = 10 * time.Second
	sc.Net.ReadTimeout = 10 * time.Second
	sc.Net.WriteTimeout = 10 * time.Second

	if cfg.ClientID != "" {
		sc.ClientID = cfg.ClientID
	} else {
		sc.ClientID = "adomnia"
	}

	if netroute.ID() != "" {
		sc.Net.Proxy.Enable, sc.Net.Proxy.Dialer = true, netroute.NetDialer{Timeout: sc.Net.DialTimeout}
	}

	if cfg.TLS {
		sc.Net.TLS.Enable = true
		tlsConfig, err := cfg.tlsConfig()
		if err != nil {
			sc.Net.Proxy.Enable, sc.Net.Proxy.Dialer = true, failingDialer{err}
		}
		sc.Net.TLS.Config = tlsConfig
	}

	if cfg.SASL != nil && cfg.SASL.Enabled {
		sc.Net.SASL.Enable = true
		sc.Net.SASL.User = cfg.SASL.Username
		sc.Net.SASL.Password = cfg.SASL.Password
		switch cfg.SASL.Mechanism {
		case "SCRAM-SHA-256":
			sc.Net.SASL.Mechanism = sarama.SASLTypeSCRAMSHA256
			sc.Net.SASL.SCRAMClientGeneratorFunc = func() sarama.SCRAMClient {
				return &XDGSCRAMClient{HashGeneratorFcn: SHA256}
			}
		case "SCRAM-SHA-512":
			sc.Net.SASL.Mechanism = sarama.SASLTypeSCRAMSHA512
			sc.Net.SASL.SCRAMClientGeneratorFunc = func() sarama.SCRAMClient {
				return &XDGSCRAMClient{HashGeneratorFcn: SHA512}
			}
		default:
			sc.Net.SASL.Mechanism = sarama.SASLTypePlaintext
		}
	}

	return sc
}

// RegisterHandlers registers the Kafka HTTP sidecar endpoints.
func RegisterHandlers(mux *http.ServeMux) {
	mux.HandleFunc("/kafka/produce", kafkaProduceHandler)
	mux.HandleFunc("/kafka/bulk-produce", kafkaBulkProduceHandler)
	mux.HandleFunc("/kafka/loadtest", kafkaLoadTestHandler)
	mux.HandleFunc("/kafka/consume", kafkaConsumeHandler)
	mux.HandleFunc("/kafka/topics", kafkaTopicsHandler)
	mux.HandleFunc("/kafka/cluster-overview", kafkaClusterOverviewHandler)
	mux.HandleFunc("/kafka/topic-detail", kafkaTopicDetailHandler)
	mux.HandleFunc("/kafka/topic-create", kafkaCreateTopicHandler)
	mux.HandleFunc("/kafka/topic-update", kafkaUpdateTopicHandler)
	mux.HandleFunc("/kafka/topic-delete", kafkaDeleteTopicHandler)
	mux.HandleFunc("/kafka/consumer-groups", kafkaConsumerGroupsHandler)
	mux.HandleFunc("/kafka/reset-offset", kafkaResetOffsetHandler)
	mux.HandleFunc("/kafka/browse", kafkaBrowseMessagesHandler)
	mux.HandleFunc("/kafka/schema-subjects", kafkaSchemaSubjectsHandler)
	mux.HandleFunc("/kafka/schema-describe", kafkaSchemaDescribeHandler)
}
