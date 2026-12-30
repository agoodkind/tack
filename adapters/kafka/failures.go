package audit

import "errors"

var (
	errAuditKafkaAtLeastOneBrokerRequired = errors.New("audit kafka: at least one broker required")
	errAuditKafkaTopic                    = errors.New("audit kafka topic")
	errAuditKafkaTopicRequired            = errors.New("audit kafka: topic required")
)
