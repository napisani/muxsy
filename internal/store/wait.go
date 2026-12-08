package store

import "time"

// Wait is a wait for an agent's turn: the one a send started, or one by the
// agent's own turn id. It ends at Deadline whatever happens.
type Wait struct {
	// ID is "w" and a number, set when the Wait is added.
	ID       string
	Send     string
	Agent    string
	Turn     string
	Deadline time.Time
	Answer   *Answer
}

// Answer is how a wait ended: a result, or the error it failed with.
type Answer struct {
	Result string
	Agent  string
	State  string
	Reason string
	Error  string
	// Code is the Error's api code; zero is bad params.
	Code int
	At   time.Time
}
