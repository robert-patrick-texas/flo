// Package model holds the types that the parts of flo hand to each other: a record as a router
// sent it, a flow as flo stores it, the settings file that the collector loads, the measures of
// routers, a query and its answer, and the truth file of a test. It also holds the interfaces
// between the parts (parts.go). Each interface has one stand-in for tests in the folder fake.
//
// Rules that hold for every type here:
//   - Times in flow data are Unix milliseconds in UTC.
//   - 0 is never written for a number that names something. It means that a program forgot to set it.
//     The three exceptions are named where they stand: an AS number, a VRF and an interface index.
//   - A measure that is not known is nil or missing. It is never 0.
package model
