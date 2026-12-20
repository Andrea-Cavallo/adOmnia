package kafka

import (
	"encoding/json/v2"
	"fmt"
	"net/http"
	"sort"

	"github.com/Andrea-Cavallo/adOmnia/internal/httputil"
	"github.com/Andrea-Cavallo/adOmnia/internal/jsonutil"
	"github.com/IBM/sarama"
)

func kafkaTopicsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}

	var cfg KafkaBrokerConfig
	if err := json.UnmarshalRead(r.Body, &cfg); err != nil {
		httputil.JSONError(w, "invalid JSON: "+err.Error(), 400)
		return
	}

	if len(cfg.Brokers) == 0 {
		httputil.JSONError(w, "brokers required", 400)
		return
	}

	sc := newSaramaConfig(cfg)
	client, err := sarama.NewClient(cfg.Brokers, sc)
	if err != nil {
		httputil.JSONError(w, "connect failed: "+err.Error(), 502)
		return
	}
	defer client.Close()

	topics, err := client.Topics()
	if err != nil {
		httputil.JSONError(w, "list topics failed: "+err.Error(), 502)
		return
	}

	brokerList := make([]map[string]any, 0)
	for _, b := range client.Brokers() {
		brokerList = append(brokerList, map[string]any{
			"id":   b.ID(),
			"addr": b.Addr(),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{
		"ok":      true,
		"topics":  topics,
		"brokers": brokerList,
	})
}

func kafkaAdminAndClient(cfg KafkaBrokerConfig) (sarama.ClusterAdmin, sarama.Client, error) {
	sc := newSaramaConfig(cfg)
	client, err := sarama.NewClient(cfg.Brokers, sc)
	if err != nil {
		return nil, nil, err
	}
	admin, err := sarama.NewClusterAdminFromClient(client)
	if err != nil {
		_ = client.Close()
		return nil, nil, err
	}
	return admin, client, nil
}

// partitionSizes reads the on-disk bytes of every partition from the brokers' log dirs,
// keeping the largest replica of each one. Brokers that refuse DescribeLogDirs (missing
// ACL, old version) are left out: sizes are informative, never a reason to fail.
func partitionSizes(admin sarama.ClusterAdmin, brokerIDs []int32) map[string]map[int32]int64 {
	sizes := map[string]map[int32]int64{}
	logDirs, err := admin.DescribeLogDirs(brokerIDs)
	if err != nil {
		return sizes
	}
	for _, dirs := range logDirs {
		for _, dir := range dirs {
			if dir.ErrorCode != sarama.ErrNoError {
				continue
			}
			for _, topic := range dir.Topics {
				if sizes[topic.Topic] == nil {
					sizes[topic.Topic] = map[int32]int64{}
				}
				for _, partition := range topic.Partitions {
					sizes[topic.Topic][partition.PartitionID] = max(sizes[topic.Topic][partition.PartitionID], partition.Size)
				}
			}
		}
	}
	return sizes
}

func brokerIDs(client sarama.Client) []int32 {
	ids := make([]int32, 0, len(client.Brokers()))
	for _, broker := range client.Brokers() {
		ids = append(ids, broker.ID())
	}
	return ids
}

func sumSizes(partitions map[int32]int64) int64 {
	var total int64
	for _, size := range partitions {
		total += size
	}
	return total
}

func kafkaClusterOverviewHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req KafkaAdminRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	if len(req.Config.Brokers) == 0 {
		httputil.JSONError(w, "brokers required", 400)
		return
	}

	admin, client, err := kafkaAdminAndClient(req.Config)
	if err != nil {
		httputil.JSONError(w, "connect failed: "+err.Error(), 502)
		return
	}
	defer admin.Close()
	defer client.Close()

	clusterBrokers, controllerID, err := admin.DescribeCluster()
	if err != nil {
		httputil.JSONError(w, "cluster overview failed: "+err.Error(), 502)
		return
	}
	topics, err := admin.ListTopics()
	if err != nil {
		httputil.JSONError(w, "list topics failed: "+err.Error(), 502)
		return
	}

	partitionCount := 0
	internalTopics := 0
	underReplicated := 0
	offlinePartitions := 0
	topicNames := make([]string, 0, len(topics))
	for name, detail := range topics {
		topicNames = append(topicNames, name)
		if len(name) > 0 && name[0] == '_' {
			internalTopics++
		}
		partitionCount += int(detail.NumPartitions)
	}
	sort.Strings(topicNames)
	metadata, _ := admin.DescribeTopics(topicNames)
	for _, topic := range metadata {
		for _, partition := range topic.Partitions {
			if partition.Leader < 0 || len(partition.OfflineReplicas) > 0 {
				offlinePartitions++
			}
			if len(partition.Isr) < len(partition.Replicas) {
				underReplicated++
			}
		}
	}

	brokers := make([]map[string]any, 0, len(clusterBrokers))
	for _, broker := range clusterBrokers {
		brokers = append(brokers, map[string]any{
			"id":         broker.ID(),
			"addr":       broker.Addr(),
			"controller": broker.ID() == controllerID,
		})
	}

	sizes := partitionSizes(admin, brokerIDs(client))
	topicSizes := make(map[string]int64, len(sizes))
	var totalBytes int64
	for name, partitions := range sizes {
		topicSizes[name] = sumSizes(partitions)
		totalBytes += topicSizes[name]
	}

	health := "healthy"
	if offlinePartitions > 0 {
		health = "critical"
	} else if underReplicated > 0 {
		health = "degraded"
	}

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{
		"ok":                 true,
		"health":             health,
		"controllerId":       controllerID,
		"brokerCount":        len(brokers),
		"topicCount":         len(topics),
		"internalTopicCount": internalTopics,
		"partitionCount":     partitionCount,
		"underReplicated":    underReplicated,
		"offlinePartitions":  offlinePartitions,
		"brokers":            brokers,
		"topics":             topicNames,
		"topicSizes":         topicSizes,
		"totalBytes":         totalBytes,
	})
}

func kafkaTopicDetailHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req KafkaTopicAdminRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	if len(req.Config.Brokers) == 0 || req.Topic == "" {
		httputil.JSONError(w, "brokers and topic required", 400)
		return
	}

	admin, client, err := kafkaAdminAndClient(req.Config)
	if err != nil {
		httputil.JSONError(w, "connect failed: "+err.Error(), 502)
		return
	}
	defer admin.Close()
	defer client.Close()

	metadata, err := admin.DescribeTopics([]string{req.Topic})
	if err != nil {
		httputil.JSONError(w, "describe topic failed: "+err.Error(), 502)
		return
	}
	if len(metadata) == 0 || metadata[0].Err != sarama.ErrNoError {
		httputil.JSONError(w, "topic not found or unavailable", 404)
		return
	}

	offsetReq := map[string]map[int32]int64{req.Topic: {}}
	for _, partition := range metadata[0].Partitions {
		offsetReq[req.Topic][partition.ID] = sarama.OffsetNewest
	}
	newest, _ := admin.ListOffsets(offsetReq, nil)
	for partition := range offsetReq[req.Topic] {
		offsetReq[req.Topic][partition] = sarama.OffsetOldest
	}
	oldest, _ := admin.ListOffsets(offsetReq, nil)

	sizes := partitionSizes(admin, brokerIDs(client))[req.Topic]
	partitions := make([]map[string]any, 0, len(metadata[0].Partitions))
	for _, partition := range metadata[0].Partitions {
		latestOffset := int64(-1)
		oldestOffset := int64(-1)
		if newest[req.Topic] != nil && newest[req.Topic][partition.ID] != nil {
			latestOffset = newest[req.Topic][partition.ID].Offset
		}
		if oldest[req.Topic] != nil && oldest[req.Topic][partition.ID] != nil {
			oldestOffset = oldest[req.Topic][partition.ID].Offset
		}
		partitions = append(partitions, map[string]any{
			"id":              partition.ID,
			"leader":          partition.Leader,
			"replicas":        partition.Replicas,
			"isr":             partition.Isr,
			"offlineReplicas": partition.OfflineReplicas,
			"oldestOffset":    oldestOffset,
			"latestOffset":    latestOffset,
			"messages":        maxInt64(0, latestOffset-oldestOffset),
			"sizeBytes":       sizes[partition.ID],
		})
	}
	sort.Slice(partitions, func(i, j int) bool { return partitions[i]["id"].(int32) < partitions[j]["id"].(int32) })

	described, err := admin.DescribeConfigs([]*sarama.ConfigResource{{Type: sarama.TopicResource, Name: req.Topic}}, sarama.DescribeConfigsOptions{})
	var configEntries []sarama.ConfigEntry
	if err == nil && len(described) > 0 {
		if described[0].ErrorCode != sarama.ErrNoError {
			err = fmt.Errorf("%w: %s", described[0].ErrorCode, described[0].ErrorMsg)
		}
		configEntries = described[0].Configs
	}
	if err != nil {
		httputil.JSONError(w, "describe topic configs failed: "+err.Error(), 502)
		return
	}
	configs := make([]map[string]any, 0, len(configEntries))
	for _, entry := range configEntries {
		configs = append(configs, map[string]any{
			"name":      entry.Name,
			"value":     entry.Value,
			"readOnly":  entry.ReadOnly,
			"default":   entry.Default,
			"source":    entry.Source.String(),
			"sensitive": entry.Sensitive,
		})
	}
	sort.Slice(configs, func(i, j int) bool { return configs[i]["name"].(string) < configs[j]["name"].(string) })

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{
		"ok":         true,
		"topic":      req.Topic,
		"isInternal": metadata[0].IsInternal,
		"partitions": partitions,
		"configs":    configs,
		"sizeBytes":  sumSizes(sizes),
	})
}

func kafkaCreateTopicHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req KafkaTopicAdminRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	if len(req.Config.Brokers) == 0 || req.Topic == "" {
		httputil.JSONError(w, "brokers and topic required", 400)
		return
	}
	if req.Partitions < 1 {
		req.Partitions = 1
	}
	if req.ReplicationFactor < 1 {
		req.ReplicationFactor = 1
	}
	configEntries := make(map[string]*string)
	for key, value := range req.Configs {
		configValue := value
		configEntries[key] = &configValue
	}
	admin, client, err := kafkaAdminAndClient(req.Config)
	if err != nil {
		httputil.JSONError(w, "connect failed: "+err.Error(), 502)
		return
	}
	defer admin.Close()
	defer client.Close()

	err = admin.CreateTopic(req.Topic, &sarama.TopicDetail{
		NumPartitions:     req.Partitions,
		ReplicationFactor: req.ReplicationFactor,
		ConfigEntries:     configEntries,
	}, req.ValidateOnly)
	if err != nil {
		httputil.JSONError(w, "create topic failed: "+err.Error(), 502)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{"ok": true, "topic": req.Topic})
}

func kafkaUpdateTopicHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req KafkaTopicAdminRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	if len(req.Config.Brokers) == 0 || req.Topic == "" {
		httputil.JSONError(w, "brokers and topic required", 400)
		return
	}
	admin, client, err := kafkaAdminAndClient(req.Config)
	if err != nil {
		httputil.JSONError(w, "connect failed: "+err.Error(), 502)
		return
	}
	defer admin.Close()
	defer client.Close()

	if req.Partitions > 0 {
		if err := admin.CreatePartitions(req.Topic, req.Partitions, nil, req.ValidateOnly); err != nil {
			httputil.JSONError(w, "create partitions failed: "+err.Error(), 502)
			return
		}
	}
	changes := make(map[string]sarama.IncrementalAlterConfigsEntry)
	for key, value := range req.Configs {
		configValue := value
		changes[key] = sarama.IncrementalAlterConfigsEntry{Operation: sarama.IncrementalAlterConfigsOperationSet, Value: &configValue}
	}
	for _, key := range req.DeleteConfigs {
		changes[key] = sarama.IncrementalAlterConfigsEntry{Operation: sarama.IncrementalAlterConfigsOperationDelete}
	}
	if len(changes) > 0 {
		if err := admin.IncrementalAlterConfig(sarama.TopicResource, req.Topic, changes, req.ValidateOnly); err != nil {
			httputil.JSONError(w, "update topic configs failed: "+err.Error(), 502)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{"ok": true, "topic": req.Topic})
}

func kafkaDeleteTopicHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req KafkaTopicAdminRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	if len(req.Config.Brokers) == 0 || req.Topic == "" {
		httputil.JSONError(w, "brokers and topic required", 400)
		return
	}
	admin, client, err := kafkaAdminAndClient(req.Config)
	if err != nil {
		httputil.JSONError(w, "connect failed: "+err.Error(), 502)
		return
	}
	defer admin.Close()
	defer client.Close()
	if err := admin.DeleteTopic(req.Topic); err != nil {
		httputil.JSONError(w, "delete topic failed: "+err.Error(), 502)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{"ok": true, "topic": req.Topic})
}

func kafkaConsumerGroupsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req KafkaConsumerGroupRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	if len(req.Config.Brokers) == 0 {
		httputil.JSONError(w, "brokers required", 400)
		return
	}
	admin, client, err := kafkaAdminAndClient(req.Config)
	if err != nil {
		httputil.JSONError(w, "connect failed: "+err.Error(), 502)
		return
	}
	defer admin.Close()
	defer client.Close()

	groupStates, err := admin.ListConsumerGroups()
	if err != nil {
		httputil.JSONError(w, "list consumer groups failed: "+err.Error(), 502)
		return
	}
	groupIDs := make([]string, 0, len(groupStates))
	if req.Group != "" {
		groupIDs = append(groupIDs, req.Group)
	} else {
		for groupID := range groupStates {
			groupIDs = append(groupIDs, groupID)
		}
	}
	sort.Strings(groupIDs)
	if len(groupIDs) > 50 {
		groupIDs = groupIDs[:50]
	}
	descriptions, _ := admin.DescribeConsumerGroups(groupIDs)
	descByID := map[string]*sarama.GroupDescription{}
	for _, desc := range descriptions {
		descByID[desc.GroupId] = desc
	}

	groups := make([]map[string]any, 0, len(groupIDs))
	for _, groupID := range groupIDs {
		topicPartitions := map[string][]int32(nil)
		if req.Topic != "" {
			partitions, err := client.Partitions(req.Topic)
			if err == nil {
				topicPartitions = map[string][]int32{req.Topic: partitions}
			}
		}
		offsets, _ := admin.ListConsumerGroupOffsets(groupID, topicPartitions)
		partitions := flattenGroupOffsets(offsets)
		latestReq := make(map[string]map[int32]int64)
		for _, item := range partitions {
			topic := item["topic"].(string)
			partition := item["partition"].(int32)
			if latestReq[topic] == nil {
				latestReq[topic] = make(map[int32]int64)
			}
			latestReq[topic][partition] = sarama.OffsetNewest
		}
		latest, _ := admin.ListOffsets(latestReq, nil)
		totalLag := int64(0)
		for _, item := range partitions {
			topic := item["topic"].(string)
			partition := item["partition"].(int32)
			current := item["offset"].(int64)
			latestOffset := int64(-1)
			if latest[topic] != nil && latest[topic][partition] != nil {
				latestOffset = latest[topic][partition].Offset
			}
			lag := int64(-1)
			if latestOffset >= 0 && current >= 0 {
				lag = maxInt64(0, latestOffset-current)
				totalLag += lag
			}
			item["latestOffset"] = latestOffset
			item["lag"] = lag
		}

		members := []map[string]any{}
		if desc := descByID[groupID]; desc != nil {
			for _, member := range desc.Members {
				assignments := map[string][]int32{}
				if assignment, err := member.GetMemberAssignment(); err == nil && assignment != nil {
					assignments = assignment.Topics
				}
				members = append(members, map[string]any{
					"memberId":        member.MemberId,
					"clientId":        member.ClientId,
					"clientHost":      member.ClientHost,
					"groupInstanceId": member.GroupInstanceId,
					"assignments":     assignments,
				})
			}
		}
		state := groupStates[groupID]
		if desc := descByID[groupID]; desc != nil && desc.State != "" {
			state = desc.State
		}
		groups = append(groups, map[string]any{
			"groupId":     groupID,
			"state":       state,
			"protocol":    valueOrEmpty(descByID[groupID], func(d *sarama.GroupDescription) string { return d.Protocol }),
			"members":     members,
			"memberCount": len(members),
			"partitions":  partitions,
			"totalLag":    totalLag,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{"ok": true, "groups": groups})
}

func kafkaResetOffsetHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req KafkaResetOffsetRequest
	if err := json.UnmarshalRead(r.Body, &req); err != nil {
		httputil.JSONError(w, "invalid JSON: "+err.Error(), 400)
		return
	}
	if len(req.Config.Brokers) == 0 || req.Group == "" || req.Topic == "" {
		httputil.JSONError(w, "brokers, group and topic required", 400)
		return
	}
	admin, client, err := kafkaAdminAndClient(req.Config)
	if err != nil {
		httputil.JSONError(w, "connect failed: "+err.Error(), 502)
		return
	}
	defer admin.Close()
	defer client.Close()
	offset := req.Offset
	if req.Mode == "earliest" || req.Mode == "latest" {
		which := sarama.OffsetNewest
		if req.Mode == "earliest" {
			which = sarama.OffsetOldest
		}
		found, err := admin.ListOffsets(map[string]map[int32]int64{req.Topic: {req.Partition: which}}, nil)
		if err != nil || found[req.Topic] == nil || found[req.Topic][req.Partition] == nil {
			httputil.JSONError(w, "offset lookup failed", 502)
			return
		}
		offset = found[req.Topic][req.Partition].Offset
	}
	resp, err := admin.AlterConsumerGroupOffsets(req.Group, map[string]map[int32]sarama.OffsetAndMetadata{
		req.Topic: {req.Partition: {Offset: offset, Metadata: "adomnia reset", LeaderEpoch: -1}},
	}, nil)
	if err != nil {
		httputil.JSONError(w, "reset offset failed: "+err.Error(), 502)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	jsonutil.MarshalWrite(w, map[string]any{"ok": true, "group": req.Group, "topic": req.Topic, "partition": req.Partition, "offset": offset, "response": resp})
}

func flattenGroupOffsets(resp *sarama.OffsetFetchResponse) []map[string]any {
	items := []map[string]any{}
	if resp == nil {
		return items
	}
	for topic, partitions := range resp.Blocks {
		for partition, block := range partitions {
			items = append(items, map[string]any{
				"topic":       topic,
				"partition":   partition,
				"offset":      block.Offset,
				"leaderEpoch": block.LeaderEpoch,
				"metadata":    block.Metadata,
				"error":       block.Err.Error(),
			})
		}
	}
	for _, group := range resp.Groups {
		for topic, partitions := range group.Blocks {
			for partition, block := range partitions {
				items = append(items, map[string]any{
					"topic":       topic,
					"partition":   partition,
					"offset":      block.Offset,
					"leaderEpoch": block.LeaderEpoch,
					"metadata":    block.Metadata,
					"error":       block.Err.Error(),
				})
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i]["topic"].(string) == items[j]["topic"].(string) {
			return items[i]["partition"].(int32) < items[j]["partition"].(int32)
		}
		return items[i]["topic"].(string) < items[j]["topic"].(string)
	})
	return items
}

func valueOrEmpty(desc *sarama.GroupDescription, getter func(*sarama.GroupDescription) string) string {
	if desc == nil {
		return ""
	}
	return getter(desc)
}
