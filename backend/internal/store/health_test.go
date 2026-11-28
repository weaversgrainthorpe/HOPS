package store

import (
	"context"
	"testing"
)

// db_health: one row, carried across a restore (design §2.8). Today in backups/.notices.json.

func TestHealthBeforeAnyCheckIsNeverChecked(t *testing.T) {
	db := created(t)
	h, err := ReadHealth(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if *h != (Health{}) {
		t.Fatalf("a new database's health: %+v", h)
	}
}

func TestAFullCheckIsRecordedWithWhen(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	for i, outcome := range HealthChecks {
		if err := RecordFullCheck(ctx, db, int64(10+i), outcome); err != nil {
			t.Fatal(err)
		}
		h, err := ReadHealth(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		if h.LastFullCheckAt != int64(10+i) || h.LastFullCheck != outcome {
			t.Fatalf("%+v", h)
		}
	}
	if err := RecordFullCheck(ctx, db, 20, "fine"); err == nil {
		t.Fatal("an outcome outside the list was stored")
	}
	if n := count(t, db, `SELECT count(*) FROM db_health`); n != 1 {
		t.Fatalf("%d rows; one only", n)
	}
}

func TestDamageKeepsWhenItWasFirstFoundAndByWhich(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	if err := RecordFullCheck(ctx, db, 5, "sound"); err != nil {
		t.Fatal(err)
	}
	if err := RecordDatabaseDamage(ctx, db, 100, "full-check", "page 4"); err != nil {
		t.Fatal(err)
	}
	// Found again later, by another check: the first time and check stay; the latest detail is kept.
	if err := RecordDatabaseDamage(ctx, db, 200, "start-check", "page 4 and 5"); err != nil {
		t.Fatal(err)
	}
	h, err := ReadHealth(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if h.DamagedAt != 100 || h.DamagedFoundBy != "full-check" || h.DamageDetail != "page 4 and 5" {
		t.Fatalf("%+v", h)
	}
	if h.LastFullCheckAt != 5 || h.LastFullCheck != "sound" {
		t.Fatalf("the last full check was lost: %+v", h)
	}
	if err := RecordDatabaseDamage(ctx, db, 300, "start-check", ""); err == nil {
		t.Fatal("damage with no detail accepted")
	}
	if err := ClearDatabaseDamage(ctx, db); err != nil {
		t.Fatal(err)
	}
	h, err = ReadHealth(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if h.DamagedAt != 0 || h.DamagedFoundBy != "" || h.DamageDetail != "" || h.LastFullCheck != "sound" {
		t.Fatalf("after clearing: %+v", h)
	}
}

func TestHealthThatCantBeReadIsAnErrorNotNeverChecked(t *testing.T) {
	db := created(t)
	ctx := context.Background()
	mustExec(t, db, `DROP TABLE db_health`)
	if h, err := ReadHealth(ctx, db); err == nil {
		t.Fatalf("an unreadable health record read as %+v", h)
	}
	// So the rotation can't take "couldn't read" for "not damaged" and delete backups.
	if plan, err := PlanRotation(ctx, db, 5); err == nil {
		t.Fatalf("a rotation planned without knowing the health: %+v", plan)
	}
}
