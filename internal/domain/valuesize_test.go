package domain_test

import (
	"errors"
	"strings"
	"testing"

	"goodkind.io/tack/internal/domain"
)

func TestCheckValueSize(t *testing.T) {
	t.Parallel()
	if err := domain.CheckValueSize("node", domain.FoundationDBValueLimit); err != nil {
		t.Fatalf("CheckValueSize at exact limit returned error: %v", err)
	}

	err := domain.CheckValueSize("node", domain.FoundationDBValueLimit+1)
	if err == nil {
		t.Fatal("CheckValueSize above limit returned nil")
	}

	if !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("error %v does not wrap ErrInvalidArgument", err)
	}

	var sizeErr *domain.ValueTooLargeError
	if !errors.As(err, &sizeErr) {
		t.Fatalf("error %T does not unwrap to *ValueTooLargeError", err)
	}

	if sizeErr.RecordKind != "node" ||
		sizeErr.ActualBytes != domain.FoundationDBValueLimit+1 ||
		sizeErr.LimitBytes != domain.FoundationDBValueLimit {
		t.Fatalf("unexpected ValueTooLargeError fields: %+v", sizeErr)
	}

	if !strings.Contains(sizeErr.Error(), "100001") ||
		!strings.Contains(sizeErr.Error(), "100000") {
		t.Fatalf("error message %q missing byte count or limit", sizeErr.Error())
	}
}
