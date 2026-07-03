package port

import "errors"

// ErrTimelineUnavailable is returned by ContractReader.History when the
// reader was built without event-store access.
var ErrTimelineUnavailable = errors.New("contract timeline unavailable: no event store configured")

// ErrNotFound is returned by readers when the requested entity does not
// exist. Implementations should wrap or return this error so the API layer
// can map it to 404; core repository not-found errors are also recognized.
var ErrNotFound = errors.New("not found")
