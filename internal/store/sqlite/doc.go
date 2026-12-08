// Package sqlite keeps the daemon's state in one SQLite database, as ADR 0024
// describes: two database/sql pools over one file in WAL mode, a writer of
// one connection and a pool of readers, with every pragma set through the DSN
// so every connection has it. It is the only package that imports a driver.
//
// A repository is a type with one aggregate's methods, each taking a context
// first. A method that writes runs in a write transaction of its own; the one
// change that spans aggregates is made by the method that needs it.
package sqlite
