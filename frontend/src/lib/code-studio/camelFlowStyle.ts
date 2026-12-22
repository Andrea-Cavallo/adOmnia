import type { CamelFlowNode } from './camelFlowGraph'

/** The color family of a node: what the step talks to, or what kind of EIP it is. Mapped to tokens in CSS. */
export type CamelTone = 'http' | 'messaging' | 'data' | 'internal' | 'file' | 'timer' | 'logic' | 'decision' | 'loop' | 'end'

const SCHEME_TONES: ReadonlyMap<string, CamelTone> = new Map([
  ...['http', 'https', 'rest', 'rest-api', 'rest-openapi', 'platform-http', 'netty-http', 'vertx-http', 'servlet', 'undertow', 'jetty', 'cxf', 'cxfrs', 'spring-ws', 'graphql', 'grpc', 'websocket', 'vertx-websocket', 'langchain4j-chat']
    .map((scheme) => [scheme, 'http'] as const),
  ...['kafka', 'jms', 'sjms', 'sjms2', 'amqp', 'activemq', 'spring-rabbitmq', 'rabbitmq', 'mqtt', 'paho', 'paho-mqtt5', 'nats', 'pulsar', 'aws2-sqs', 'aws2-sns', 'aws2-kinesis', 'google-pubsub', 'azure-servicebus', 'azure-eventhubs']
    .map((scheme) => [scheme, 'messaging'] as const),
  ...['sql', 'sql-stored', 'jdbc', 'jpa', 'mongodb', 'cassandraql', 'spring-redis', 'redis', 'infinispan', 'caffeine-cache', 'aws2-ddb', 'elasticsearch', 'opensearch', 'couchdb', 'neo4j', 'mybatis']
    .map((scheme) => [scheme, 'data'] as const),
  ...['direct', 'direct-vm', 'seda', 'vm', 'disruptor', 'bean', 'class', 'controlbus', 'mock', 'stub', 'log', 'dataset']
    .map((scheme) => [scheme, 'internal'] as const),
  ...['file', 'ftp', 'ftps', 'sftp', 'aws2-s3', 'azure-storage-blob', 'google-storage', 'minio', 'smb']
    .map((scheme) => [scheme, 'file'] as const),
  ...['timer', 'scheduler', 'quartz', 'cron'].map((scheme) => [scheme, 'timer'] as const),
])

export function camelTone(node: Pick<CamelFlowNode, 'kind' | 'scheme'>): CamelTone {
  if (node.kind === 'decision') return 'decision'
  if (node.kind === 'loop' || node.kind === 'parallel') return 'loop'
  if (node.kind === 'end') return 'end'
  return (node.scheme && SCHEME_TONES.get(node.scheme)) || (node.scheme ? 'internal' : 'logic')
}

/** "kafka:orders?groupId=x" → "orders" for the card, the full URI goes in the tooltip. */
export function camelShortDetail(node: Pick<CamelFlowNode, 'detail' | 'scheme'>): string {
  const detail = node.detail.trim()
  if (!node.scheme) return detail
  return detail.slice(node.scheme.length + 1).replace(/^\/\//, '').split('?')[0] || detail
}
