package store

import (
	"context"
	"os"
	"testing"
	"time"
)

// Una sonda cancellata mentre il poller la controllava non deve far perdere
// gli stati delle altre sonde dello stesso gruppo.
func TestWriteStatesDeletedProbeDB(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL non impostata")
	}
	ctx := context.Background()
	st, err := Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var dev, keep, gone int64
	if err := st.Pool.QueryRow(ctx, `INSERT INTO devices(name,address) VALUES('test-stati','192.0.2.77') RETURNING id`).Scan(&dev); err != nil {
		t.Fatal(err)
	}
	defer st.Pool.Exec(ctx, `DELETE FROM devices WHERE id=$1`, dev)
	st.Pool.QueryRow(ctx, `INSERT INTO probes(device_id,kind) VALUES($1,'ping') RETURNING id`, dev).Scan(&keep)
	st.Pool.QueryRow(ctx, `INSERT INTO probes(device_id,kind) VALUES($1,'ping') RETURNING id`, dev).Scan(&gone)
	st.Pool.Exec(ctx, `DELETE FROM probes WHERE id=$1`, gone)

	now := time.Now()
	err = st.WriteStates(ctx, []StateUpdate{
		{ProbeID: gone, Status: "up", OldStatus: "unknown", At: now, Changed: true},
		{ProbeID: keep, Status: "down", OldStatus: "unknown", At: now, Changed: true},
	})
	if err != nil {
		t.Fatalf("una sonda cancellata non deve far fallire il gruppo: %v", err)
	}
	var status string
	var events int
	st.Pool.QueryRow(ctx, `SELECT status FROM probe_state WHERE probe_id=$1`, keep).Scan(&status)
	st.Pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE probe_id=$1`, keep).Scan(&events)
	if status != "down" || events != 1 {
		t.Fatalf("stato=%q eventi=%d", status, events)
	}
}
