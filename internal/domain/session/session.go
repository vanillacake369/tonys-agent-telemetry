package session

// session.go is the application-service layer of the Session bounded
// context. Types live in types.go.
//
// During the Phase R1-R5 migration, parsers / discoverers / per-
// provider repos still live in internal/data and are reached through
// their original import path; this package owns the canonical TYPES
// (via type aliasing in data/model.go), and function bodies move here
// in subsequent steps until internal/data is empty and deleted.
//
// New code should:
//   - declare values of `session.Session`, `session.Turn`, etc.
//   - call `data.ParseSessionHeader` etc. for now (will become
//     `session.ParseSessionHeader` once bodies move)
