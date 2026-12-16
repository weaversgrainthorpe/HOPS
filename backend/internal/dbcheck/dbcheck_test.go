package dbcheck

import (
	"context"
	"errors"
	"testing"
)

func TestClassifyCheckErr(t *testing.T) {
	ctx := context.Background()
	if Classify(ctx, errors.New("database is locked (5) (SQLITE_BUSY)")) != FailBusy {
		t.Error("locked is busy")
	}
	if Classify(ctx, errors.New("database disk image is malformed (11)")) != FailDamaged {
		t.Error("malformed is damage")
	}
	if Classify(ctx, context.DeadlineExceeded) != FailTimeout {
		t.Error("out of time is busy")
	}
	if Classify(ctx, errors.New("other")) != FailOther {
		t.Error("other")
	}
}
