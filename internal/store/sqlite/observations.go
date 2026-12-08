package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/store"
)

// An observation is kept as the JSON of its domain type, with the columns a
// query looks at beside it. Saving one table is a diff: a row whose JSON is
// unchanged is not written, a row that is gone is deleted.

// stored is the JSON of every row of a table, by key.
func stored(ctx context.Context, tx *sql.Tx, table, keyColumn, bodyColumn string) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT "+keyColumn+", "+bodyColumn+" FROM "+table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	bodies := make(map[string]string)
	for rows.Next() {
		var key, body string
		if err := rows.Scan(&key, &body); err != nil {
			return nil, err
		}
		bodies[key] = body
	}
	return bodies, rows.Err()
}

// forget deletes the rows of table whose key is not in keep.
func forget(ctx context.Context, tx *sql.Tx, table, keyColumn string, have map[string]string, keep func(string) bool) error {
	for key := range have {
		if keep(key) {
			continue
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE "+keyColumn+" = ?", key); err != nil {
			return err
		}
	}
	return nil
}

// counter reads the named counter inside tx, zero when it was never set.
func counter(ctx context.Context, from queryer, name string) (uint64, error) {
	var value uint64
	err := from.QueryRowContext(ctx, "SELECT value FROM counters WHERE name = ?", name).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return value, err
}

func setCounter(ctx context.Context, tx *sql.Tx, name string, value uint64) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO counters (name, value) VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value", name, value)
	return err
}

// Agents is the repository of the agents last seen.
type Agents struct{ db *DB }

func (db *DB) Agents() *Agents { return &Agents{db} }

var _ store.Agents = (*Agents)(nil)

func (r *Agents) Load(ctx context.Context) (agents.Snapshot, error) {
	snapshot := agents.Snapshot{Agents: make(map[string]agents.Agent)}
	rows, err := r.db.read.QueryContext(ctx, "SELECT id, body FROM agents")
	if err != nil {
		return agents.Snapshot{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, body string
		var agent agents.Agent
		if err := rows.Scan(&id, &body); err != nil {
			return agents.Snapshot{}, err
		}
		if err := json.Unmarshal([]byte(body), &agent); err != nil {
			return agents.Snapshot{}, fmt.Errorf("agent %s: %w", id, err)
		}
		snapshot.Agents[id] = agent
	}
	if err := rows.Err(); err != nil {
		return agents.Snapshot{}, err
	}
	snapshot.Next, err = counter(ctx, r.db.read, counterAgent)
	return snapshot, err
}

func (r *Agents) Save(ctx context.Context, snapshot agents.Snapshot) error {
	return r.db.inTx(ctx, func(tx *sql.Tx) error { return saveAgents(ctx, tx, snapshot) })
}

func saveAgents(ctx context.Context, tx *sql.Tx, snapshot agents.Snapshot) error {
	have, err := stored(ctx, tx, "agents", "id", "body")
	if err != nil {
		return err
	}
	for id, agent := range snapshot.Agents {
		body, err := json.Marshal(agent)
		if err != nil {
			return err
		}
		if have[id] == string(body) {
			continue
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO agents (id, body) VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET body = excluded.body", id, string(body))
		if err != nil {
			return err
		}
	}
	if err := forget(ctx, tx, "agents", "id", have, func(id string) bool { _, ok := snapshot.Agents[id]; return ok }); err != nil {
		return err
	}
	return setCounter(ctx, tx, counterAgent, snapshot.Next)
}

// Deliveries is the repository of the messages sent to agents.
type Deliveries struct{ db *DB }

func (db *DB) Deliveries() *Deliveries { return &Deliveries{db} }

var _ store.Deliveries = (*Deliveries)(nil)

func (r *Deliveries) Load(ctx context.Context) (delivery.Ledger, error) {
	ledger := delivery.Ledger{Sends: make(map[string]delivery.Send)}
	rows, err := r.db.read.QueryContext(ctx, "SELECT id, body FROM sends")
	if err != nil {
		return delivery.Ledger{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, body string
		var send delivery.Send
		if err := rows.Scan(&id, &body); err != nil {
			return delivery.Ledger{}, err
		}
		if err := json.Unmarshal([]byte(body), &send); err != nil {
			return delivery.Ledger{}, fmt.Errorf("send %s: %w", id, err)
		}
		ledger.Sends[id] = send
	}
	if err := rows.Err(); err != nil {
		return delivery.Ledger{}, err
	}
	ledger.Next, err = counter(ctx, r.db.read, counterSend)
	return ledger, err
}

func (r *Deliveries) Save(ctx context.Context, ledger delivery.Ledger, alongside *agents.Snapshot) error {
	return r.db.inTx(ctx, func(tx *sql.Tx) error {
		if err := saveLedger(ctx, tx, ledger); err != nil {
			return err
		}
		if alongside != nil {
			return saveAgents(ctx, tx, *alongside)
		}
		return nil
	})
}

func saveLedger(ctx context.Context, tx *sql.Tx, ledger delivery.Ledger) error {
	have, err := stored(ctx, tx, "sends", "id", "body")
	if err != nil {
		return err
	}
	for id, send := range ledger.Sends {
		body, err := json.Marshal(send)
		if err != nil {
			return err
		}
		if have[id] == string(body) {
			continue
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO sends (id, body) VALUES (?, ?) ON CONFLICT (id) DO UPDATE SET body = excluded.body", id, string(body))
		if err != nil {
			return err
		}
	}
	if err := forget(ctx, tx, "sends", "id", have, func(id string) bool { _, ok := ledger.Sends[id]; return ok }); err != nil {
		return err
	}
	return setCounter(ctx, tx, counterSend, ledger.Next)
}

// Automations is the repository of what the automations engine keeps.
type Automations struct{ db *DB }

func (db *DB) Automations() *Automations { return &Automations{db} }

var _ store.Automations = (*Automations)(nil)

func (r *Automations) Load(ctx context.Context) (automations.Saved, error) {
	saved := automations.Saved{Runtime: make(map[string]automations.Automation), States: make(map[string]automations.State)}
	err := eachBody(ctx, r.db.read, "automations", "name", "spec", func(name, body string) error {
		var automation automations.Automation
		if err := json.Unmarshal([]byte(body), &automation); err != nil {
			return fmt.Errorf("automation %s: %w", name, err)
		}
		saved.Runtime[name] = automation
		return nil
	})
	if err != nil {
		return automations.Saved{}, err
	}
	err = eachBody(ctx, r.db.read, "automation_states", "key", "body", func(key, body string) error {
		var state automations.State
		if err := json.Unmarshal([]byte(body), &state); err != nil {
			return fmt.Errorf("automation state %s: %w", key, err)
		}
		saved.States[key] = state
		return nil
	})
	if err != nil {
		return automations.Saved{}, err
	}
	saved.NextRun, err = counter(ctx, r.db.read, counterRun)
	if err != nil {
		return automations.Saved{}, err
	}
	var at sql.NullInt64
	if err := r.db.read.QueryRowContext(ctx, "SELECT (SELECT disabled_at_ns FROM automation_suspension WHERE id = 1)").Scan(&at); err != nil {
		return automations.Saved{}, err
	}
	if at.Valid {
		saved.DisabledAt = time.Unix(0, at.Int64)
	}
	return saved, nil
}

// RecordDisabled preserves the first disabled startup as the suspension boundary.
func (r *Automations) RecordDisabled(ctx context.Context, at time.Time) error {
	return r.db.inTx(ctx, func(tx *sql.Tx) error { return saveAutomationSuspension(ctx, tx, at) })
}

func saveAutomationSuspension(ctx context.Context, tx *sql.Tx, at time.Time) error {
	if !at.IsZero() {
		_, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO automation_suspension (id, disabled_at_ns) VALUES (1, ?)", at.UnixNano())
		return err
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM automation_suspension WHERE id = 1")
	return err
}

// eachBody calls each with the key and the body of every row of table.
func eachBody(ctx context.Context, from queryer, table, keyColumn, bodyColumn string, each func(key, body string) error) error {
	rows, err := from.QueryContext(ctx, "SELECT "+keyColumn+", "+bodyColumn+" FROM "+table)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key, body string
		if err := rows.Scan(&key, &body); err != nil {
			return err
		}
		if err := each(key, body); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (r *Automations) Save(ctx context.Context, saved automations.Saved) error {
	return r.db.inTx(ctx, func(tx *sql.Tx) error { return saveAutomations(ctx, tx, saved) })
}

func saveAutomations(ctx context.Context, tx *sql.Tx, saved automations.Saved) error {
	have, err := stored(ctx, tx, "automations", "name", "spec")
	if err != nil {
		return err
	}
	for name, automation := range saved.Runtime {
		body, err := json.Marshal(automation)
		if err != nil {
			return err
		}
		if have[name] == string(body) {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO automations (name, spec) VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET spec = excluded.spec", name, string(body)); err != nil {
			return err
		}
	}
	if err := forget(ctx, tx, "automations", "name", have, func(name string) bool { _, ok := saved.Runtime[name]; return ok }); err != nil {
		return err
	}
	have, err = stored(ctx, tx, "automation_states", "key", "body")
	if err != nil {
		return err
	}
	for key, state := range saved.States {
		body, err := json.Marshal(state)
		if err != nil {
			return err
		}
		if have[key] == string(body) {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO automation_states (key, body) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET body = excluded.body", key, string(body)); err != nil {
			return err
		}
	}
	if err := forget(ctx, tx, "automation_states", "key", have, func(key string) bool { _, ok := saved.States[key]; return ok }); err != nil {
		return err
	}
	if err := setCounter(ctx, tx, counterRun, saved.NextRun); err != nil {
		return err
	}
	return saveAutomationSuspension(ctx, tx, saved.DisabledAt)
}
