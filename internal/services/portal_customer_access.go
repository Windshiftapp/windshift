package services

import (
	"context"
	"errors"
	"fmt"

	"windshift/internal/database"
	"windshift/internal/repository"
)

// loadVisiblePortalCustomerIdentity resolves a portal customer only when the
// actor may see the customer directory. Missing and forbidden customers share
// repository.ErrNotFound so callers can mask existence.
func loadVisiblePortalCustomerIdentity(ctx context.Context, db database.Database, perm *PermissionService, actorID, customerID int) (email string, err error) {
	if actorID <= 0 || customerID <= 0 || perm == nil {
		return "", repository.ErrNotFound
	}
	_, email, err = repository.NewPortalCustomerRepository(db).GetIdentity(ctx, customerID)
	if err != nil {
		return "", err
	}
	allowed, err := NewTimePermissionService(db, perm).HasCustomersManagePermission(actorID)
	if err != nil {
		return "", fmt.Errorf("check customer visibility: %w", err)
	}
	if !allowed {
		return "", repository.ErrNotFound
	}
	return email, nil
}

func isPortalCustomerNotFound(err error) bool {
	return errors.Is(err, repository.ErrNotFound)
}
