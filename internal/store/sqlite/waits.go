package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/napisani/muxsy/internal/store"
)

// Waits is the repository of the waits for agents' turns.
type Waits struct{ db *DB }

func (db *DB) Waits() *Waits { return &Waits{db} }

var _ store.Waits = (*Waits)(nil)

// counter names; an engine's count is kept so a restart goes on from it.
const (
	counterWait  = "wait"
	counterAgent = "agent"
	counterSend  = "send"
	counterRun   = "run"
)

// answerBody is an Answer as it is kept.
type answerBody struct {
	Result string    `json:"result,omitempty"`
	Agent  string    `json:"agent,omitempty"`
	State  string    `json:"state,omitempty"`
	Reason string    `json:"reason,omitempty"`
	Error  string    `json:"error,omitempty"`
	Code   int       `json:"code,omitempty"`
	At     time.Time `json:"at"`
}

func encodeAnswer(answer *store.Answer) (string, error) {
	if answer == nil {
		return "", nil
	}
	encoded, err := json.Marshal(answerBody{Result: answer.Result, Agent: answer.Agent, State: answer.State, Reason: answer.Reason, Error: answer.Error, Code: answer.Code, At: answer.At})
	return string(encoded), err
}

func decodeAnswer(text string) (*store.Answer, error) {
	if text == "" {
		return nil, nil
	}
	var body answerBody
	if err := json.Unmarshal([]byte(text), &body); err != nil {
		return nil, err
	}
	return &store.Answer{Result: body.Result, Agent: body.Agent, State: body.State, Reason: body.Reason, Error: body.Error, Code: body.Code, At: body.At}, nil
}

func (r *Waits) Get(ctx context.Context, id string) (store.Wait, bool, error) {
	var (
		wait     store.Wait
		deadline int64
		answer   string
	)
	err := r.db.read.QueryRowContext(ctx, "SELECT id, send, agent, turn, deadline, answer FROM waits WHERE id = ?", id).Scan(&wait.ID, &wait.Send, &wait.Agent, &wait.Turn, &deadline, &answer)
	if errors.Is(err, sql.ErrNoRows) {
		return store.Wait{}, false, nil
	}
	if err != nil {
		return store.Wait{}, false, err
	}
	wait.Deadline = timeOf(deadline)
	if wait.Answer, err = decodeAnswer(answer); err != nil {
		return store.Wait{}, false, err
	}
	return wait, true, nil
}

func (r *Waits) Add(ctx context.Context, wait store.Wait, now time.Time, kept time.Duration) (string, error) {
	var id string
	err := r.db.inTx(ctx, func(tx *sql.Tx) error {
		// A wait is kept for a while after its answer, or its deadline when
		// nothing asked again.
		cutoff := now.Add(-kept).UnixMilli()
		if _, err := tx.ExecContext(ctx, "DELETE FROM waits WHERE CASE WHEN answered = 0 THEN deadline ELSE answered END < ?", cutoff); err != nil {
			return err
		}
		next, err := bump(ctx, tx, counterWait)
		if err != nil {
			return err
		}
		id = "w" + strconv.FormatUint(next, 10)
		answer, err := encodeAnswer(wait.Answer)
		if err != nil {
			return err
		}
		var answered int64
		if wait.Answer != nil {
			answered = millis(wait.Answer.At)
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO waits (id, send, agent, turn, deadline, answer, answered) VALUES (?, ?, ?, ?, ?, ?, ?)", id, wait.Send, wait.Agent, wait.Turn, millis(wait.Deadline), answer, answered)
		return err
	})
	return id, err
}

func (r *Waits) Decide(ctx context.Context, id string, answer store.Answer) (store.Answer, error) {
	encoded, err := encodeAnswer(&answer)
	if err != nil {
		return store.Answer{}, err
	}
	var standing store.Answer
	err = r.db.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE waits SET answer = ?, answered = ? WHERE id = ? AND answer = ''", encoded, millis(answer.At), id); err != nil {
			return err
		}
		var kept string
		err := tx.QueryRowContext(ctx, "SELECT answer FROM waits WHERE id = ?", id).Scan(&kept)
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrNotFound
		}
		if err != nil {
			return err
		}
		decided, err := decodeAnswer(kept)
		if err != nil {
			return err
		}
		if decided == nil {
			return errors.New("wait decision was not saved")
		}
		standing = *decided
		return nil
	})
	if err != nil {
		return store.Answer{}, err
	}
	return standing, nil
}

// bump adds one to the named counter inside tx and returns the new count.
func bump(ctx context.Context, tx *sql.Tx, name string) (uint64, error) {
	var value uint64
	err := tx.QueryRowContext(ctx, "INSERT INTO counters (name, value) VALUES (?, 1) ON CONFLICT (name) DO UPDATE SET value = value + 1 RETURNING value", name).Scan(&value)
	return value, err
}
