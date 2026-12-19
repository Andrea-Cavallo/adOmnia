package kafka

import (
	"testing"

	"github.com/IBM/sarama"
)

type logDirsAdmin struct {
	sarama.ClusterAdmin
	dirs map[int32][]sarama.DescribeLogDirsResponseDirMetadata
}

func (a logDirsAdmin) DescribeLogDirs([]int32) (map[int32][]sarama.DescribeLogDirsResponseDirMetadata, error) {
	return a.dirs, nil
}

func dir(code sarama.KError, topic string, partition int32, size int64) sarama.DescribeLogDirsResponseDirMetadata {
	return sarama.DescribeLogDirsResponseDirMetadata{ErrorCode: code, Topics: []sarama.DescribeLogDirsResponseTopic{{
		Topic: topic, Partitions: []sarama.DescribeLogDirsResponsePartition{{PartitionID: partition, Size: size}},
	}}}
}

func TestPartitionSizesKeepsLargestReplicaAndSkipsFailedDirs(t *testing.T) {
	admin := logDirsAdmin{dirs: map[int32][]sarama.DescribeLogDirsResponseDirMetadata{
		1: {dir(sarama.ErrNoError, "orders", 0, 100), dir(sarama.ErrNoError, "orders", 1, 40)},
		2: {dir(sarama.ErrNoError, "orders", 0, 120), dir(sarama.ErrKafkaStorageError, "orders", 1, 999)},
	}}
	sizes := partitionSizes(admin, []int32{1, 2})
	if sizes["orders"][0] != 120 || sizes["orders"][1] != 40 {
		t.Fatalf("sizes = %v", sizes)
	}
	if total := sumSizes(sizes["orders"]); total != 160 {
		t.Fatalf("total = %d", total)
	}
}

func TestKafkaMessageSizeCountsKeyValueAndHeaders(t *testing.T) {
	msg := &sarama.ConsumerMessage{Key: []byte("k1"), Value: []byte("hello"), Headers: []*sarama.RecordHeader{{Key: []byte("h"), Value: []byte("vv")}}}
	if got := kafkaMessageFromSarama(msg).Size; got != 10 {
		t.Fatalf("size = %d, want 10", got)
	}
}
