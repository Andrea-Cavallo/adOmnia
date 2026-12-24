package docker

func getPresets() map[string]PresetDef {
	return map[string]PresetDef{
		// ── 1. PostgreSQL ─────────────────────────────────────────────────
		"postgres": {
			ID:          "postgres",
			Name:        "PostgreSQL",
			Description: "Relational database, version 16 Alpine",
			Tag:         "database",
			Services: map[string]DockerService{
				"postgres": {
					Image: "postgres:16-alpine",
					Ports: []string{"127.0.0.1:${POSTGRES_PORT:-5432}:5432"},
					Environment: map[string]string{
						"POSTGRES_USER":     "${POSTGRES_USER:-postgres}",
						"POSTGRES_PASSWORD": "${POSTGRES_PASSWORD:-postgres}",
						"POSTGRES_DB":       "${POSTGRES_DB:-adomnia}",
					},
					Volumes: []string{"postgres_data:/var/lib/postgresql/data"},
					Restart: "unless-stopped",
					HealthCheck: &HealthCheck{
						Test:     []string{"CMD-SHELL", "pg_isready -U ${POSTGRES_USER:-postgres}"},
						Interval: "10s",
						Timeout:  "5s",
						Retries:  5,
					},
				},
			},
			Volumes: []string{"postgres_data"},
			EnvVars: map[string]string{
				"POSTGRES_PORT":     "5432",
				"POSTGRES_USER":     "postgres",
				"POSTGRES_PASSWORD": "postgres",
				"POSTGRES_DB":       "adomnia",
			},
			ReadmeIntro: "Connect using `psql -h localhost -p ${POSTGRES_PORT:-5432} -U ${POSTGRES_USER:-postgres} -d ${POSTGRES_DB:-adomnia}` or any PostgreSQL client.",
			ReadmeSteps: []string{"Start the container", "Connect with your preferred client"},
		},

		// ── 2. MySQL ──────────────────────────────────────────────────────
		"mysql": {
			ID:          "mysql",
			Name:        "MySQL",
			Description: "Relational database, version 8.4",
			Tag:         "database",
			Services: map[string]DockerService{
				"mysql": {
					Image: "mysql:8.4",
					Ports: []string{"127.0.0.1:${MYSQL_PORT:-3306}:3306"},
					Environment: map[string]string{
						"MYSQL_ROOT_PASSWORD": "${MYSQL_ROOT_PASSWORD:-root}",
						"MYSQL_DATABASE":      "${MYSQL_DATABASE:-adomnia}",
						"MYSQL_USER":          "${MYSQL_USER:-adomnia}",
						"MYSQL_PASSWORD":      "${MYSQL_PASSWORD:-adomnia}",
					},
					Volumes: []string{"mysql_data:/var/lib/mysql"},
					Restart: "unless-stopped",
					HealthCheck: &HealthCheck{
						Test:     []string{"CMD", "mysqladmin", "ping", "-h", "localhost"},
						Interval: "10s",
						Timeout:  "5s",
						Retries:  5,
					},
				},
			},
			Volumes: []string{"mysql_data"},
			EnvVars: map[string]string{
				"MYSQL_PORT":          "3306",
				"MYSQL_ROOT_PASSWORD": "root",
				"MYSQL_DATABASE":      "adomnia",
				"MYSQL_USER":          "adomnia",
				"MYSQL_PASSWORD":      "adomnia",
			},
			ReadmeIntro: "Connect using `mysql -h 127.0.0.1 -P ${MYSQL_PORT:-3306} -u ${MYSQL_USER:-adomnia} -p` or any MySQL client.",
		},

		// ── 3. MongoDB ────────────────────────────────────────────────────
		"mongodb": {
			ID:          "mongodb",
			Name:        "MongoDB",
			Description: "Document database, version 7",
			Tag:         "database",
			Services: map[string]DockerService{
				"mongodb": {
					Image: "mongo:7",
					Ports: []string{"127.0.0.1:${MONGO_PORT:-27017}:27017"},
					Environment: map[string]string{
						"MONGO_INITDB_ROOT_USERNAME": "${MONGO_USER:-admin}",
						"MONGO_INITDB_ROOT_PASSWORD": "${MONGO_PASSWORD:-admin}",
					},
					Volumes: []string{"mongo_data:/data/db"},
					Restart: "unless-stopped",
					HealthCheck: &HealthCheck{
						Test:     []string{"CMD", "mongosh", "--eval", "db.adminCommand('ping')"},
						Interval: "10s",
						Timeout:  "5s",
						Retries:  5,
					},
				},
			},
			Volumes: []string{"mongo_data"},
			EnvVars: map[string]string{
				"MONGO_PORT":     "27017",
				"MONGO_USER":     "admin",
				"MONGO_PASSWORD": "admin",
			},
			ReadmeIntro: "Connect using `mongosh mongodb://${MONGO_USER:-admin}:${MONGO_PASSWORD:-admin}@localhost:${MONGO_PORT:-27017}` or any MongoDB client.",
		},

		// ── 4. Redis ──────────────────────────────────────────────────────
		"redis": {
			ID:          "redis",
			Name:        "Redis",
			Description: "In-memory data store, version 7 Alpine",
			Tag:         "cache",
			Services: map[string]DockerService{
				"redis": {
					Image:   "redis:7-alpine",
					Ports:   []string{"127.0.0.1:${REDIS_PORT:-6379}:6379"},
					Command: "redis-server --requirepass ${REDIS_PASSWORD:-redis} --appendonly yes",
					Volumes: []string{"redis_data:/data"},
					Restart: "unless-stopped",
					HealthCheck: &HealthCheck{
						Test:     []string{"CMD", "redis-cli", "ping"},
						Interval: "10s",
						Timeout:  "5s",
						Retries:  5,
					},
				},
			},
			Volumes: []string{"redis_data"},
			EnvVars: map[string]string{
				"REDIS_PORT":     "6379",
				"REDIS_PASSWORD": "redis",
			},
			ReadmeIntro: "Connect using `redis-cli -h localhost -p ${REDIS_PORT:-6379} -a ${REDIS_PASSWORD:-redis}` or any Redis client.",
		},

		// ── 5. RabbitMQ ───────────────────────────────────────────────────
		"rabbitmq": {
			ID:          "rabbitmq",
			Name:        "RabbitMQ",
			Description: "Message broker with management UI, version 4",
			Tag:         "messaging",
			Services: map[string]DockerService{
				"rabbitmq": {
					Image: "rabbitmq:4-management-alpine",
					Ports: []string{
						"127.0.0.1:${RABBITMQ_AMQP_PORT:-5672}:5672",
						"127.0.0.1:${RABBITMQ_MGMT_PORT:-15672}:15672",
					},
					Environment: map[string]string{
						"RABBITMQ_DEFAULT_USER": "${RABBITMQ_USER:-guest}",
						"RABBITMQ_DEFAULT_PASS": "${RABBITMQ_PASSWORD:-guest}",
					},
					Volumes: []string{"rabbitmq_data:/var/lib/rabbitmq"},
					Restart: "unless-stopped",
					HealthCheck: &HealthCheck{
						Test:     []string{"CMD", "rabbitmq-diagnostics", "check_port_connectivity"},
						Interval: "10s",
						Timeout:  "5s",
						Retries:  5,
					},
				},
			},
			Volumes: []string{"rabbitmq_data"},
			EnvVars: map[string]string{
				"RABBITMQ_AMQP_PORT": "5672",
				"RABBITMQ_MGMT_PORT": "15672",
				"RABBITMQ_USER":      "guest",
				"RABBITMQ_PASSWORD":  "guest",
			},
			ReadmeIntro: "AMQP on port `${RABBITMQ_AMQP_PORT:-5672}`. Management UI at http://localhost:${RABBITMQ_MGMT_PORT:-15672} (user: `${RABBITMQ_USER:-guest}` / pass: `${RABBITMQ_PASSWORD:-guest}`).",
		},

		// ── 6. Kafka ──────────────────────────────────────────────────────
		"kafka": {
			ID:          "kafka",
			Name:        "Kafka",
			Description: "Apache Kafka with KRaft mode (no ZooKeeper)",
			Tag:         "messaging",
			Services: map[string]DockerService{
				"kafka": {
					Image: "apache/kafka:latest",
					Ports: []string{"127.0.0.1:${KAFKA_PORT:-9092}:9092"},
					Environment: map[string]string{
						"KAFKA_NODE_ID":                                  "1",
						"KAFKA_PROCESS_ROLES":                            "broker,controller",
						"KAFKA_LISTENERS":                                "PLAINTEXT://0.0.0.0:9092,CONTROLLER://0.0.0.0:9093",
						"KAFKA_ADVERTISED_LISTENERS":                     "PLAINTEXT://localhost:${KAFKA_PORT:-9092}",
						"KAFKA_CONTROLLER_LISTENER_NAMES":                "CONTROLLER",
						"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP":           "CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT",
						"KAFKA_CONTROLLER_QUORUM_VOTERS":                 "1@localhost:9093",
						"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR":         "1",
						"KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR": "1",
						"KAFKA_TRANSACTION_STATE_LOG_MIN_ISR":            "1",
						"KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS":         "0",
						"KAFKA_NUM_PARTITIONS":                           "3",
					},
					Volumes: []string{"kafka_data:/var/lib/kafka/data"},
					Restart: "unless-stopped",
					HealthCheck: &HealthCheck{
						Test:     []string{"CMD-SHELL", "kafka-topics.sh --bootstrap-server localhost:9092 --list"},
						Interval: "10s",
						Timeout:  "10s",
						Retries:  10,
					},
				},
			},
			Volumes: []string{"kafka_data"},
			EnvVars: map[string]string{
				"KAFKA_PORT": "9092",
			},
			ReadmeIntro: "Bootstrap server at `localhost:${KAFKA_PORT:-9092}`. Uses KRaft mode — no ZooKeeper required. Use `kafka-topics.sh --bootstrap-server localhost:${KAFKA_PORT:-9092} --list` to verify.",
		},

		// ── 7. Kafka UI ───────────────────────────────────────────────────
		"kafka-ui": {
			ID:          "kafka-ui",
			Name:        "Kafka UI",
			Description: "Web UI for Apache Kafka management",
			Tag:         "ui",
			Services: map[string]DockerService{
				"kafka-ui": {
					Image: "provectuslabs/kafka-ui:latest",
					Ports: []string{"127.0.0.1:${KAFKA_UI_PORT:-8080}:8080"},
					Environment: map[string]string{
						"KAFKA_CLUSTERS_0_NAME":             "local",
						"KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS": "host.docker.internal:${KAFKA_PORT:-9092}",
					},
					Restart: "unless-stopped",
				},
			},
			EnvVars: map[string]string{
				"KAFKA_UI_PORT": "8080",
				"KAFKA_PORT":    "9092",
			},
			ReadmeIntro: "Web UI at http://localhost:${KAFKA_UI_PORT:-8080}. Connects to an existing local Kafka broker via `host.docker.internal:${KAFKA_PORT:-9092}`.",
		},

		// ── 8. Mock Server ────────────────────────────────────────────────
		"mock-server": {
			ID:          "mock-server",
			Name:        "Mock Server",
			Description: "REST API mock server (JSON Server)",
			Tag:         "api",
			Services: map[string]DockerService{
				"mock-server": {
					Image:   "williamyeh/json-server:latest",
					Ports:   []string{"127.0.0.1:${MOCK_PORT:-3000}:3000"},
					Volumes: []string{"./mock-db.json:/data/db.json"},
					Command: "--watch /data/db.json --host 0.0.0.0",
					Restart: "unless-stopped",
				},
			},
			EnvVars: map[string]string{
				"MOCK_PORT": "3000",
			},
			ReadmeIntro: "REST API mock at http://localhost:${MOCK_PORT:-3000}. Create a `mock-db.json` file in the same directory with your data. See https://github.com/typicode/json-server for the schema.",
			ReadmeSteps: []string{"Create `mock-db.json` with your data", "Start the container", "Access at http://localhost:3000"},
		},

		// ── 9. REST Mock + PostgreSQL ─────────────────────────────────────
		"rest-mock+postgres": {
			ID:          "rest-mock+postgres",
			Name:        "REST Mock + PostgreSQL",
			Description: "JSON Server mock API backed by PostgreSQL",
			Tag:         "combo",
			Services: map[string]DockerService{
				"postgres": {
					Image: "postgres:16-alpine",
					Ports: []string{"127.0.0.1:${POSTGRES_PORT:-5432}:5432"},
					Environment: map[string]string{
						"POSTGRES_USER":     "${POSTGRES_USER:-postgres}",
						"POSTGRES_PASSWORD": "${POSTGRES_PASSWORD:-postgres}",
						"POSTGRES_DB":       "${POSTGRES_DB:-adomnia}",
					},
					Volumes: []string{"postgres_data:/var/lib/postgresql/data"},
					Restart: "unless-stopped",
					HealthCheck: &HealthCheck{
						Test:     []string{"CMD-SHELL", "pg_isready -U ${POSTGRES_USER:-postgres}"},
						Interval: "10s",
						Timeout:  "5s",
						Retries:  5,
					},
				},
				"mock-server": {
					Image:   "williamyeh/json-server:latest",
					Ports:   []string{"127.0.0.1:${MOCK_PORT:-3000}:3000"},
					Volumes: []string{"./mock-db.json:/data/db.json"},
					Command: "--watch /data/db.json --host 0.0.0.0",
					Restart: "unless-stopped",
				},
			},
			Volumes: []string{"postgres_data"},
			EnvVars: map[string]string{
				"POSTGRES_PORT":     "5432",
				"POSTGRES_USER":     "postgres",
				"POSTGRES_PASSWORD": "postgres",
				"POSTGRES_DB":       "adomnia",
				"MOCK_PORT":         "3000",
			},
			ReadmeIntro: "REST API mock at http://localhost:${MOCK_PORT:-3000} with PostgreSQL at `localhost:${POSTGRES_PORT:-5432}`.",
		},

		// ── 10. REST Mock + Kafka ─────────────────────────────────────────
		"rest-mock+kafka": {
			ID:          "rest-mock+kafka",
			Name:        "REST Mock + Kafka",
			Description: "JSON Server mock API with Kafka event streaming",
			Tag:         "combo",
			Services: map[string]DockerService{
				"kafka": {
					Image: "apache/kafka:latest",
					Ports: []string{"127.0.0.1:${KAFKA_PORT:-9092}:9092"},
					Environment: map[string]string{
						"KAFKA_NODE_ID":                                  "1",
						"KAFKA_PROCESS_ROLES":                            "broker,controller",
						"KAFKA_LISTENERS":                                "PLAINTEXT://0.0.0.0:9092,CONTROLLER://0.0.0.0:9093",
						"KAFKA_ADVERTISED_LISTENERS":                     "PLAINTEXT://localhost:${KAFKA_PORT:-9092}",
						"KAFKA_CONTROLLER_LISTENER_NAMES":                "CONTROLLER",
						"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP":           "CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT",
						"KAFKA_CONTROLLER_QUORUM_VOTERS":                 "1@localhost:9093",
						"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR":         "1",
						"KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR": "1",
						"KAFKA_TRANSACTION_STATE_LOG_MIN_ISR":            "1",
						"KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS":         "0",
						"KAFKA_NUM_PARTITIONS":                           "3",
					},
					Volumes: []string{"kafka_data:/var/lib/kafka/data"},
					Restart: "unless-stopped",
					HealthCheck: &HealthCheck{
						Test:     []string{"CMD-SHELL", "kafka-topics.sh --bootstrap-server localhost:9092 --list"},
						Interval: "10s",
						Timeout:  "10s",
						Retries:  10,
					},
				},
				"mock-server": {
					Image:   "williamyeh/json-server:latest",
					Ports:   []string{"127.0.0.1:${MOCK_PORT:-3000}:3000"},
					Volumes: []string{"./mock-db.json:/data/db.json"},
					Command: "--watch /data/db.json --host 0.0.0.0",
					Restart: "unless-stopped",
				},
			},
			Volumes: []string{"kafka_data"},
			EnvVars: map[string]string{
				"KAFKA_PORT": "9092",
				"MOCK_PORT":  "3000",
			},
			ReadmeIntro: "REST API mock at http://localhost:${MOCK_PORT:-3000} with Kafka at `localhost:${KAFKA_PORT:-9092}`.",
		},

		// ── 11. Kafka + UI ────────────────────────────────────────────────
		"kafka+ui": {
			ID:          "kafka+ui",
			Name:        "Kafka + UI",
			Description: "Apache Kafka with web management UI",
			Tag:         "combo",
			Services: map[string]DockerService{
				"kafka": {
					Image: "apache/kafka:latest",
					Ports: []string{"127.0.0.1:${KAFKA_PORT:-9092}:9092"},
					Environment: map[string]string{
						"KAFKA_NODE_ID":                                  "1",
						"KAFKA_PROCESS_ROLES":                            "broker,controller",
						"KAFKA_LISTENERS":                                "PLAINTEXT://0.0.0.0:9092,CONTROLLER://0.0.0.0:9093",
						"KAFKA_ADVERTISED_LISTENERS":                     "PLAINTEXT://localhost:${KAFKA_PORT:-9092}",
						"KAFKA_CONTROLLER_LISTENER_NAMES":                "CONTROLLER",
						"KAFKA_LISTENER_SECURITY_PROTOCOL_MAP":           "CONTROLLER:PLAINTEXT,PLAINTEXT:PLAINTEXT",
						"KAFKA_CONTROLLER_QUORUM_VOTERS":                 "1@localhost:9093",
						"KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR":         "1",
						"KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR": "1",
						"KAFKA_TRANSACTION_STATE_LOG_MIN_ISR":            "1",
						"KAFKA_GROUP_INITIAL_REBALANCE_DELAY_MS":         "0",
						"KAFKA_NUM_PARTITIONS":                           "3",
					},
					Volumes: []string{"kafka_data:/var/lib/kafka/data"},
					Restart: "unless-stopped",
					HealthCheck: &HealthCheck{
						Test:     []string{"CMD-SHELL", "kafka-topics.sh --bootstrap-server localhost:9092 --list"},
						Interval: "10s",
						Timeout:  "10s",
						Retries:  10,
					},
				},
				"kafka-ui": {
					Image: "provectuslabs/kafka-ui:latest",
					Ports: []string{"127.0.0.1:${KAFKA_UI_PORT:-8080}:8080"},
					Environment: map[string]string{
						"KAFKA_CLUSTERS_0_NAME":             "local",
						"KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS": "kafka:9092",
					},
					DependsOn: []string{"kafka"},
					Restart:   "unless-stopped",
				},
			},
			Volumes: []string{"kafka_data"},
			EnvVars: map[string]string{
				"KAFKA_PORT":    "9092",
				"KAFKA_UI_PORT": "8080",
			},
			ReadmeIntro: "Kafka at `localhost:${KAFKA_PORT:-9092}`. Web UI at http://localhost:${KAFKA_UI_PORT:-8080}.",
		},

		// ── 12. OpenTelemetry Collector ───────────────────────────────────
		"otel": {
			ID:          "otel",
			Name:        "OpenTelemetry Collector",
			Description: "OTel Collector for traces, metrics, and logs",
			Tag:         "observability",
			Services: map[string]DockerService{
				"otel-collector": {
					Image: "otel/opentelemetry-collector-contrib:latest",
					Ports: []string{
						"127.0.0.1:${OTEL_GRPC_PORT:-4317}:4317",
						"127.0.0.1:${OTEL_HTTP_PORT:-4318}:4318",
						"127.0.0.1:${OTEL_METRICS_PORT:-8888}:8888",
					},
					Volumes: []string{"./otel-config.yaml:/etc/otelcol/config.yaml"},
					Command: "--config /etc/otelcol/config.yaml",
					Restart: "unless-stopped",
				},
			},
			EnvVars: map[string]string{
				"OTEL_GRPC_PORT":    "4317",
				"OTEL_HTTP_PORT":    "4318",
				"OTEL_METRICS_PORT": "8888",
			},
			ReadmeIntro: "gRPC endpoint at `localhost:${OTEL_GRPC_PORT:-4317}`, HTTP at `localhost:${OTEL_HTTP_PORT:-4318}`. Create an `otel-config.yaml` with your pipeline configuration.",
			ReadmeSteps: []string{"Create `otel-config.yaml` with receivers/processors/exporters", "Start the container", "Send telemetry via OTLP"},
		},

		// ── 13. Jaeger ────────────────────────────────────────────────────
		"jaeger": {
			ID:          "jaeger",
			Name:        "Jaeger",
			Description: "Distributed tracing platform, all-in-one",
			Tag:         "observability",
			Services: map[string]DockerService{
				"jaeger": {
					Image: "jaegertracing/all-in-one:latest",
					Ports: []string{
						"127.0.0.1:${JAEGER_UI_PORT:-16686}:16686",
						"127.0.0.1:${JAEGER_GRPC_PORT:-4317}:4317",
						"127.0.0.1:${JAEGER_THRIFT_PORT:-6831}:6831/udp",
						"127.0.0.1:${JAEGER_THRIFT_HTTP_PORT:-14268}:14268",
					},
					Environment: map[string]string{
						"COLLECTOR_OTLP_ENABLED": "true",
					},
					Restart: "unless-stopped",
				},
			},
			EnvVars: map[string]string{
				"JAEGER_UI_PORT":          "16686",
				"JAEGER_GRPC_PORT":        "4317",
				"JAEGER_THRIFT_PORT":      "6831",
				"JAEGER_THRIFT_HTTP_PORT": "14268",
			},
			ReadmeIntro: "Jaeger UI at http://localhost:${JAEGER_UI_PORT:-16686}. OTLP gRPC at `localhost:${JAEGER_GRPC_PORT:-4317}`, Thrift at `localhost:${JAEGER_THRIFT_PORT:-6831}`.",
		},

		// ── 14. Prometheus ────────────────────────────────────────────────
		"prometheus": {
			ID:          "prometheus",
			Name:        "Prometheus",
			Description: "Metrics collection and alerting",
			Tag:         "observability",
			Services: map[string]DockerService{
				"prometheus": {
					Image:   "prom/prometheus:latest",
					Ports:   []string{"127.0.0.1:${PROMETHEUS_PORT:-9090}:9090"},
					Volumes: []string{"./prometheus.yml:/etc/prometheus/prometheus.yml", "prometheus_data:/prometheus"},
					Command: "--config.file=/etc/prometheus/prometheus.yml --storage.tsdb.path=/prometheus",
					Restart: "unless-stopped",
				},
			},
			Volumes: []string{"prometheus_data"},
			EnvVars: map[string]string{
				"PROMETHEUS_PORT": "9090",
			},
			ReadmeIntro: "Prometheus UI at http://localhost:${PROMETHEUS_PORT:-9090}. Create a `prometheus.yml` configuration file with your scrape targets.",
			ReadmeSteps: []string{"Create `prometheus.yml` with scrape configs", "Start the container", "Access at http://localhost:9090"},
		},

		// ── 15. Grafana ───────────────────────────────────────────────────
		"grafana": {
			ID:          "grafana",
			Name:        "Grafana",
			Description: "Observability dashboards and visualization",
			Tag:         "observability",
			Services: map[string]DockerService{
				"grafana": {
					Image: "grafana/grafana:latest",
					Ports: []string{"127.0.0.1:${GRAFANA_PORT:-3000}:3000"},
					Environment: map[string]string{
						"GF_SECURITY_ADMIN_USER":     "${GRAFANA_USER:-admin}",
						"GF_SECURITY_ADMIN_PASSWORD": "${GRAFANA_PASSWORD:-admin}",
					},
					Volumes: []string{"grafana_data:/var/lib/grafana"},
					Restart: "unless-stopped",
				},
			},
			Volumes: []string{"grafana_data"},
			EnvVars: map[string]string{
				"GRAFANA_PORT":     "3000",
				"GRAFANA_USER":     "admin",
				"GRAFANA_PASSWORD": "admin",
			},
			ReadmeIntro: "Grafana UI at http://localhost:${GRAFANA_PORT:-3000} (user: `${GRAFANA_USER:-admin}` / pass: `${GRAFANA_PASSWORD:-admin}`). Add Prometheus as a data source from the Connections menu.",
		},
	}
}
