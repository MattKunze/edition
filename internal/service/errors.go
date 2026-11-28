// Package service holds Edition's domain service layer: the read, mutation,
// and feed-management operations shared by the JSON API and future
// protocol adapters (GReader/Fever).
package service

import "errors"

var (
	// ErrNotFound reports that the requested domain object does not exist.
	ErrNotFound = errors.New("not found")

	// ErrConflict reports a uniqueness or state conflict, such as adding a
	// feed whose URL is already subscribed.
	ErrConflict = errors.New("conflict")

	// ErrInvalidInput reports a malformed or unsupported request, such as an
	// unknown stream scope or a feedback value outside -1/0/1.
	ErrInvalidInput = errors.New("invalid input")

	// ErrUnavailable reports that an optional capability (such as AI preview)
	// is not configured on this server.
	ErrUnavailable = errors.New("service unavailable")
)
