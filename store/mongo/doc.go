// Package mongo is a MongoDB store driver registered as "mongo".
//
// It is compiled only without the nomongo build tag. Building with
// -tags nomongo leaves this package empty, so the "mongo" driver is not
// registered and the MongoDB client library is not linked into the binary.
package mongo
