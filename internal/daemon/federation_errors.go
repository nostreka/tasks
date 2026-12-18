package daemon

import (
	"errors"

	"github.com/nostreka/tasks/internal/api"
	"github.com/nostreka/tasks/internal/db"
)

func federationReadOnlyError(err error) error {
	if errors.Is(err, db.ErrFederatedReadOnly) {
		return api.NewError(409, "federated_read_only", err.Error(), "", nil)
	}
	return nil
}
