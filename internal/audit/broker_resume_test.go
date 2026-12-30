package audit

import (
	"context"
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
	coreaudit "goodkind.io/tack/core/audit"
)

type checkpointStore struct {
	partition coreaudit.TopicPartition
	next      int64
}

func (store *checkpointStore) NextOffset(
	_ context.Context,
	partition coreaudit.TopicPartition,
) (int64, error) {
	if partition != store.partition {
		return 0, nil
	}

	return store.next, nil
}

func (store *checkpointStore) ProjectBatch(
	_ context.Context,
	partition coreaudit.TopicPartition,
	records []coreaudit.DeliveryRecord,
) error {
	store.partition = partition
	store.next = records[len(records)-1].Offset + 1

	return nil
}

func TestAssignedDeliveryOffsetsResumeAtCheckpoint(t *testing.T) {
	store := &checkpointStore{}
	consumer := &Consumer{store: store}
	partition := coreaudit.TopicPartition{Topic: "audit-fixture", Partition: 1}
	record := &kgo.Record{Topic: partition.Topic, Partition: partition.Partition, Offset: 2}
	if err := consumer.projectBatch(t.Context(), partition, []*kgo.Record{record}); err != nil {
		t.Fatal(err)
	}

	assigned, err := assignedDeliveryOffsets(store)(
		t.Context(),
		assignedOffsets{
			partition.Topic: {partition.Partition: kgo.NewOffset().At(99)},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if got, want := assigned[partition.Topic][partition.Partition], kgo.NoResetOffset().At(
		3,
	); got != want {
		t.Fatalf("Kafka assigned offset = %v, want %v", got, want)
	}
}
