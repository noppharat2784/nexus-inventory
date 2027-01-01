//go:build integration

package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/noppharat2784/nexus-crud/internal/testdb"
)

// Install only on the test-owned stock_movements table, for one fixture product.
func installMovementTrigger(t *testing.T, f verificationFixture, timing, body string) {
	t.Helper()
	ddl := fmt.Sprintf(`
		CREATE FUNCTION g02_inject_movement() RETURNS trigger LANGUAGE plpgsql AS $trigger$
		BEGIN
			%s
			RETURN NEW;
		END;
		$trigger$;
		CREATE TRIGGER g02_inject_movement %s INSERT ON stock_movements
			FOR EACH ROW WHEN (NEW.product_id = %d)
			EXECUTE FUNCTION g02_inject_movement();`, body, timing, f.productID)
	if _, err := f.pool.Exec(testdb.Context(t), ddl, pgx.QueryExecModeSimpleProtocol); err != nil {
		t.Fatalf("install fixture trigger: %v", err)
	}
}

func TestPostgresTransactionRollback(t *testing.T) {
	t.Run("ReservationCommitInsert", func(t *testing.T) {
		f := newVerificationFixture(t)
		id := f.reserve(t, 4)
		before := f.snapshot(t)
		assertReservations(t, before, testdb.Reservation{ID: id, Status: "RESERVED", Quantity: 4})
		installMovementTrigger(t, f, "BEFORE", fmt.Sprintf(`
			IF NEW.movement_type = 'OUT' AND NEW.quantity = 4
				AND NEW.stock_before = 10 AND NEW.stock_after = 6
				AND (SELECT actual_stock FROM products WHERE product_id = NEW.product_id) = 6
				AND (SELECT status FROM reservations WHERE reservation_id = %d) = 'COMMITTED'
			THEN
				RAISE EXCEPTION USING ERRCODE = 'P0201', MESSAGE = 'G02 commit OUT blocked after both updates';
			END IF;`, id))

		err := f.update(testdb.Context(t), id, 4, "COMMITTED")
		if pgErr := assertSQLState(t, err, "P0201"); pgErr.Message != "G02 commit OUT blocked after both updates" {
			t.Fatalf("unexpected injection message: %s", pgErr.Message)
		}
		assertUnchanged(t, before, f.snapshot(t))
		t.Log("P0201 after stock 10→6 and status COMMITTED inside transaction; committed state stayed 10/4/6, RESERVED, zero OUT")
	})
	t.Run("StockMovementInsert", func(t *testing.T) {
		f := newVerificationFixture(t)
		f.reserve(t, 2)
		before := f.snapshot(t)
		installMovementTrigger(t, f, "BEFORE", `
			IF NEW.movement_type = 'IN' AND NEW.quantity = 3
				AND NEW.stock_before = 10 AND NEW.stock_after = 13
				AND (SELECT actual_stock FROM products WHERE product_id = NEW.product_id) = 13
			THEN
				RAISE EXCEPTION USING ERRCODE = 'P0202', MESSAGE = 'G02 IN blocked after stock update';
			END IF;`)

		if pgErr := assertSQLState(t, f.move(testdb.Context(t), "IN", 3), "P0202"); pgErr.Message != "G02 IN blocked after stock update" {
			t.Fatalf("unexpected injection message: %s", pgErr.Message)
		}
		assertUnchanged(t, before, f.snapshot(t))
		t.Log("P0202 after stock 10→13 inside transaction; committed state stayed 10/2/8 with zero movements")
	})
	t.Run("PreCommitResponseRead", func(t *testing.T) {
		f := newVerificationFixture(t)
		f.reserve(t, 2)
		before := f.snapshot(t)
		ctx := testdb.Context(t)
		// Sequence advancement survives transaction rollback and proves the trigger deleted the row.
		if _, err := f.pool.Exec(ctx, "CREATE SEQUENCE g02_readback_trigger_calls"); err != nil {
			t.Fatal(err)
		}
		installMovementTrigger(t, f, "AFTER", `
			DELETE FROM stock_movements WHERE movement_id = NEW.movement_id;
			IF FOUND THEN
				PERFORM nextval('g02_readback_trigger_calls');
			END IF;`)

		assertError(t, f.move(ctx, "OUT", 3), pgx.ErrNoRows)
		var calls int64
		var called bool
		if err := f.pool.QueryRow(ctx, "SELECT last_value, is_called FROM g02_readback_trigger_calls").Scan(&calls, &called); err != nil {
			t.Fatal(err)
		}
		if calls != 1 || !called {
			t.Fatalf("readback trigger did not delete exactly one response row: calls=%d, called=%v", calls, called)
		}
		assertUnchanged(t, before, f.snapshot(t))
		t.Log("AFTER INSERT trigger removed the returned movement row; getByID returned pgx.ErrNoRows; stock deduction rolled back")
	})
	t.Run("CancellationReleasesProductLock", func(t *testing.T) {
		f := newVerificationFixture(t)
		f.reserve(t, 2)
		before := f.snapshot(t)
		ctx := testdb.Context(t)
		// Include the isolated schema in the advisory key because the lock
		// namespace is database-wide and fixture IDs can repeat across schemas.
		installMovementTrigger(t, f, "BEFORE",
			"PERFORM pg_advisory_xact_lock(hashtextextended(current_schema()::text, NEW.product_id));")
		gate, err := f.pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer gate.Release()
		gateTx, err := gate.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := gateTx.Rollback(cleanup); err != nil {
				t.Errorf("release test advisory lock: %v", err)
			}
		}()
		if _, err := gateTx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended(current_schema()::text, $1))", f.productID); err != nil {
			t.Fatal(err)
		}
		observer, err := f.pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer observer.Release()

		opCtx, cancelOperation := context.WithCancel(ctx)
		result := make(chan error, 1)
		done := make(chan struct{})
		go func() {
			defer close(done)
			result <- f.move(opCtx, "OUT", 3)
		}()
		defer func() {
			cancelOperation()
			select {
			case <-done:
			case <-time.After(8 * time.Second):
				t.Error("production worker did not exit during cleanup")
			}
		}()

		// Observe a real blocker relationship before canceling. The worker is
		// already in the movement trigger, after taking the Product lock.
		waitCtx, stopWaiting := context.WithTimeout(ctx, 5*time.Second)
		defer stopWaiting()
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		var workerPID int32
		for workerPID == 0 {
			err := observer.QueryRow(waitCtx, `
				SELECT COALESCE(min(pid), 0) FROM pg_stat_activity
				WHERE datname = current_database() AND $1 = ANY(pg_blocking_pids(pid))`,
				int32(gate.Conn().PgConn().PID())).Scan(&workerPID)
			if err != nil {
				t.Fatalf("observe production lock wait: %v", err)
			}
			if workerPID == 0 {
				select {
				case err := <-result:
					t.Fatalf("worker exited before reaching trigger barrier: %v", err)
				case <-waitCtx.Done():
					t.Fatal("worker never entered the trigger lock wait")
				case <-ticker.C:
				}
			}
		}
		var stock int64
		lockSQL := "SELECT actual_stock FROM products WHERE product_id = $1 FOR UPDATE NOWAIT"
		assertSQLState(t, observer.QueryRow(ctx, lockSQL, f.productID).Scan(&stock), "55P03")
		cancelOperation()
		select {
		case err := <-result:
			assertError(t, err, context.Canceled)
		case <-time.After(5 * time.Second):
			t.Fatal("canceled operation did not return within five seconds")
		}
		// A canceled pgx connection may finish shutting down asynchronously.
		// Retry only lock conflicts within a short deadline, while the test gate is still held.
		unlockCtx, stopUnlock := context.WithTimeout(ctx, 5*time.Second)
		defer stopUnlock()
		for {
			err := observer.QueryRow(unlockCtx, lockSQL, f.productID).Scan(&stock)
			if err == nil {
				break
			}
			assertSQLState(t, err, "55P03")
			select {
			case <-unlockCtx.Done():
				t.Fatal("independent connection could not acquire the Product lock after cancellation")
			case <-ticker.C:
			}
		}
		if stock != before.Actual {
			t.Fatalf("stock after cancellation = %d, want %d", stock, before.Actual)
		}
		assertUnchanged(t, before, f.snapshot(t))
		t.Logf("worker PID %d held Product lock (55P03) while blocked at trigger; context canceled, independent NOWAIT then succeeded, inventory unchanged", workerPID)
	})
}
